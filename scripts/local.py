#!/usr/bin/env python3
"""Start and manage a complete Next Chapter installation for this checkout."""
from __future__ import annotations

import argparse
import fcntl
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import socket
import subprocess
import sys
import tempfile
import urllib.request
from urllib.parse import urlsplit

from career_config import render_config
import local_archive

ROOT = Path(__file__).resolve().parents[1]
SOURCE = ROOT / "vendor/weknora-career"
STATE = ROOT / ".runtime/local"
ENV_FILE = STATE / "stack.env"
SERVICES = ("postgres", "redis", "rag", "reader", "web")
PYTHON_MIRRORS = {"pypi": "https://files.pythonhosted.org", "ustc": "https://mirrors.ustc.edu.cn/pypi"}
KEY_BYTES = {
    "NC_LOCAL_DB_PASSWORD": 24,
    "NC_LOCAL_REDIS_PASSWORD": 24,
    "NC_LOCAL_JWT_SECRET": 32,
    "NC_LOCAL_SYSTEM_AES_KEY": 16,
    "NC_LOCAL_READER_TOKEN": 32,
    "NC_LOCAL_APP_KEY": 32,
}


def port_number(value):
    try:
        port = int(value)
    except ValueError:
        port = 0
    if not 1 <= port <= 65535:
        raise ValueError("Web 端口应在 1 到 65535 之间")
    return port


def first_web_port():
    for port in range(16200, 16232):
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as probe:
            try:
                probe.bind(("127.0.0.1", port))
            except OSError:
                continue
            return port
    raise ValueError("常用端口都已被占用，请用 up --port 指定一个空闲端口")


def write_file(path, data, mode, *, first_writer=False):
    """Link a fully written initial key file exactly once, including concurrent starts."""
    fd, temporary = tempfile.mkstemp(dir=path.parent, prefix="." + path.name)
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as out:
            out.write(data)
        os.chmod(temporary, mode)
        if first_writer:
            try:
                os.link(temporary, path)
            except FileExistsError:
                pass
        else:
            os.replace(temporary, path)
    finally:
        Path(temporary).unlink(missing_ok=True)


def image_reference(value):
    if not re.fullmatch(r"ghcr\.io/[a-z0-9][a-z0-9._-]*/[a-z0-9][a-z0-9._-]*:[a-f0-9]{40}", value):
        raise ValueError("预构建镜像应为 ghcr.io/组织/仓库:40位提交摘要")
    return value


def public_origin(value):
    # This value also goes into a Compose env file. Accept a bare HTTPS origin only.
    invalid = "公开网址须为 https://域名（可带端口），不能包含账号、路径、查询参数或片段"
    if not re.fullmatch(r"https://[a-zA-Z0-9.-]+(?::[0-9]{1,5})?/?", value):
        raise ValueError(invalid)
    parts = urlsplit(value)
    host = parts.hostname or ""
    if not all(re.fullmatch(r"[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?", label) for label in host.split(".")):
        raise ValueError(invalid)
    if parts.port == 0:
        raise ValueError(invalid)
    return "https://" + host + (":" + str(parts.port) if parts.port and parts.port != 443 else "")


def read_state(path=ENV_FILE):
    if not path.is_file() or path.is_symlink():
        raise ValueError("当前克隆尚未初始化，先运行 python3 scripts/local.py up")
    lines = [line for line in path.read_text(encoding="utf-8").splitlines() if line]
    env = dict(line.split("=", 1) for line in lines)
    allowed = set(KEY_BYTES) | {"NC_LOCAL_PROJECT", "NC_LOCAL_PORT", "NC_LOCAL_PYTHON_ARTIFACT_BASE",
                                "NC_LOCAL_IMAGE_PREFIX", "NC_LOCAL_IMAGE_TAG", "NC_LOCAL_DAILY_JOBS", "NC_LOCAL_PUBLIC_ORIGIN"}
    if (len(lines) != len(env) or set(env) - allowed or
            env.get("NC_LOCAL_PYTHON_ARTIFACT_BASE", PYTHON_MIRRORS["pypi"]) not in PYTHON_MIRRORS.values()):
        raise ValueError("stack.env 包含重复或无法识别的配置")
    if env.get("NC_LOCAL_DAILY_JOBS", "0") not in ("0", "1", "all"):
        raise ValueError("每日岗位同步配置无效")
    if "NC_LOCAL_PUBLIC_ORIGIN" in env:
        public_origin(env["NC_LOCAL_PUBLIC_ORIGIN"])
    if "NC_LOCAL_IMAGE_PREFIX" in env or "NC_LOCAL_IMAGE_TAG" in env:
        image_reference(env.get("NC_LOCAL_IMAGE_PREFIX", "") + ":" + env.get("NC_LOCAL_IMAGE_TAG", ""))
    for name, length in KEY_BYTES.items():
        if not re.fullmatch(rf"[a-f0-9]{{{length * 2}}}", env.get(name, "")):
            raise ValueError("stack.env 不完整，请恢复本次安装的备份后重试")
    if not re.fullmatch(r"next-chapter-[a-f0-9]{10}", env.get("NC_LOCAL_PROJECT", "")):
        raise ValueError("stack.env 的 Compose 项目标识无效")
    if str(port_number(env.get("NC_LOCAL_PORT", ""))) != env.get("NC_LOCAL_PORT"):
        raise ValueError("stack.env 端口无效")
    return env


def encode_state(env):
    return "".join(f"{key}={value}\n" for key, value in env.items())


def available_port(port, current=None):
    if not port:
        return first_web_port()
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as probe:
        try:
            # A just-stopped Docker proxy can leave TIME_WAIT sockets on macOS.
            # Check that we can actually listen without displacing another listener.
            probe.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
            probe.bind(("127.0.0.1", port))
            probe.listen(1)
            return port
        except OSError:
            pass
    if current and current["NC_LOCAL_PORT"] == str(port):
        ports = local_archive.output("ps", "--filter", "label=com.docker.compose.project=" + current["NC_LOCAL_PROJECT"],
                                     "--filter", "label=com.docker.compose.service=web", "--format", "{{.Ports}}")
        if f"127.0.0.1:{port}->18100/tcp" in ports:
            return port
    raise ValueError(f"Web 端口 {port} 不可用，可用 --port {first_web_port()} 改用空闲端口")


def check_space(use_images):
    free = shutil.disk_usage(ROOT).free / (1024 ** 3)
    recommended = 8 if use_images else 30
    print(f"工作区所在磁盘可用 {free:.1f} GiB，首次启动建议预留 {recommended} GiB。", flush=True)
    if free < 1:
        raise ValueError("工作区磁盘剩余不足 1 GiB，请释放空间后重试")
    if free < recommended:
        print("空间可能不足，请一并检查 Docker 虚拟磁盘的可用空间。", file=sys.stderr)


def initialize(port, python_mirror, images=None, build=False, daily_jobs=None, origin=None):
    if not (SOURCE / "go.mod").is_file():
        raise ValueError("缺少 vendor/weknora-career，请使用包含后端源码的完整检出")
    config = render_config(SOURCE)
    STATE.mkdir(parents=True, mode=0o700, exist_ok=True)
    if STATE.resolve() != STATE:
        raise ValueError("本地配置目录不能是符号链接")
    if not ENV_FILE.exists():
        env = {key: secrets.token_hex(size) for key, size in KEY_BYTES.items()}
        env.update(NC_LOCAL_PROJECT="next-chapter-" + secrets.token_hex(5), NC_LOCAL_PORT=str(port or first_web_port()),
                   NC_LOCAL_PYTHON_ARTIFACT_BASE=PYTHON_MIRRORS[python_mirror or "pypi"])
        write_file(ENV_FILE, encode_state(env), 0o600, first_writer=True)
    env = read_state()
    updates = {}
    if origin:
        updates["NC_LOCAL_PUBLIC_ORIGIN"] = public_origin(origin)
    elif origin == "":
        env.pop("NC_LOCAL_PUBLIC_ORIGIN", None)
    if daily_jobs is not None:
        updates["NC_LOCAL_DAILY_JOBS"] = "all" if daily_jobs == "all" else ("1" if daily_jobs else "0")
    if port:
        updates["NC_LOCAL_PORT"] = str(port)
    if python_mirror:
        updates["NC_LOCAL_PYTHON_ARTIFACT_BASE"] = PYTHON_MIRRORS[python_mirror]
    if images:
        updates["NC_LOCAL_IMAGE_PREFIX"], updates["NC_LOCAL_IMAGE_TAG"] = images.split(":")
    if build:
        env.pop("NC_LOCAL_IMAGE_PREFIX", None)
        env.pop("NC_LOCAL_IMAGE_TAG", None)
    if build or origin == "" or any(env.get(key) != value for key, value in updates.items()):
        env.update(updates)
        write_file(ENV_FILE, encode_state(env), 0o600)
    # This file contains public settings only; the unprivileged container UID needs read access.
    path = STATE / "career.yaml"
    if not path.is_file() or path.read_text(encoding="utf-8") != config:
        write_file(path, config, 0o644)
    return env


def compose(env, *args, capture=False):
    command = ["docker", "compose", "--project-directory", str(ROOT), "--env-file", str(ENV_FILE),
               "-p", env["NC_LOCAL_PROJECT"], "-f", str(ROOT / "compose.yaml")]
    if env.get("NC_LOCAL_IMAGE_PREFIX"):
        command.extend(["-f", str(ROOT / "scripts/compose.images.yaml")])
    command.extend(args)
    # The application's native .env and exported NC_LOCAL_* from another checkout do not supply this stack's keys.
    process_env = {k: v for k, v in os.environ.items() if not k.startswith("NC_LOCAL_")}
    daily_jobs = env.get("NC_LOCAL_DAILY_JOBS")
    if daily_jobs in ("1", "all"):
        process_env.setdefault("JOB_SYNC_HOURS", "24")
        process_env.setdefault("JOB_SYNC_SOURCES", "all" if daily_jobs == "all" else "stapply-jd,riotgames,duolingo,hmgroup")
    return subprocess.run(command, cwd=ROOT, env=process_env, check=True, text=True,
                          stdout=subprocess.PIPE if capture else None).stdout


def service_states(rows):
    states = {}
    for row in rows:
        # "compose run web" also reports Service=web. Its short-lived CLI
        # process has no HTTP listener and must not replace the server's state.
        labels = row.get("Labels") or {}
        if isinstance(labels, str):
            labels = dict(part.split("=", 1) for part in labels.split(",") if "=" in part)
        if str(labels.get("com.docker.compose.oneoff", "")).lower() == "true":
            continue
        states[row["Service"]] = (row.get("State"), row.get("Health"))
    return states


def status(env):
    output = compose(env, "ps", "--all", "--format", "json", capture=True).strip()
    if output.startswith("["):
        rows = json.loads(output)
    else:
        rows = [json.loads(line) for line in output.splitlines() if line]
    states = service_states(rows)
    for service in SERVICES:
        state, health = states.get(service, ("stopped", ""))
        print(f"{service}: {state} {health}".rstrip())
    if any(states.get(service) != ("running", "healthy") for service in SERVICES):
        return False
    base = "http://127.0.0.1:" + env["NC_LOCAL_PORT"]
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    with opener.open(base + "/health", timeout=8) as response:
        healthy = json.load(response)
    if healthy.get("service") != "next-chapter" or healthy.get("ready") is not True:
        raise ValueError("端口上的响应与下一程不匹配，请核对 Web 端口")
    with opener.open(base + "/ready", timeout=8) as response:
        ready = json.load(response)
    if not all(ready.get(name) is True for name in ("ready", "database", "materials")):
        raise ValueError("Web 已启动，但数据库或资料服务尚未就绪")
    if env.get("NC_LOCAL_PUBLIC_ORIGIN"):
        print("本机后端已就绪。请通过 HTTPS 入口核验反向代理：" + env["NC_LOCAL_PUBLIC_ORIGIN"])
    else:
        print("下一程已就绪：" + base)
    return True


def arguments():
    parser = argparse.ArgumentParser(description="下一程本地 Docker 工作区")
    sub = parser.add_subparsers(dest="action", required=True)
    for action, label in (("up", "构建并启动全部服务"), ("init", "只准备安装配置")):
        command = sub.add_parser(action, help=label)
        command.add_argument("--port", type=port_number, help="Web 回环端口，首次默认 16200")
        command.add_argument("--python-mirror", choices=tuple(PYTHON_MIRRORS), help="选择并记住解析器依赖的下载源")
        schedule = command.add_mutually_exclusive_group()
        schedule.add_argument("--daily-jobs", action=argparse.BooleanOptionalAction, default=None,
                              help="记住每日自动同步京东、拳头游戏、多邻国和 H&M 岗位的选择")
        schedule.add_argument("--daily-jobs-all", dest="daily_jobs", action="store_const", const="all",
                              help="记住每日同步全部公开来源的选择，下载量较大")
        site = command.add_mutually_exclusive_group()
        site.add_argument("--public-origin", type=public_origin, metavar="https://HOST", help="记住反向代理对外提供的 HTTPS 地址")
        site.add_argument("--local-origin", dest="public_origin", action="store_const", const="", help="切回回环地址")
        if action == "up":
            source = command.add_mutually_exclusive_group()
            source.add_argument("--images", type=image_reference, metavar="ghcr.io/OWNER/REPO:SHA", help="使用并记住预构建镜像")
            source.add_argument("--build", action="store_true", help="切回本地源码构建")
    backup = sub.add_parser("backup", help="停机后冷备份到仓库外的新目录")
    backup.add_argument("directory", type=Path)
    restore = sub.add_parser("restore", help="在未初始化的克隆里从完整冷备份恢复")
    restore.add_argument("directory", type=Path)
    restore.add_argument("--port", type=port_number, help="恢复后使用的空闲端口")
    sub.add_parser("status", help="检查五个服务和 Web 健康接口")
    sub.add_parser("stop", help="停止此工作区，保留数据")
    logs = sub.add_parser("logs", help="显示选定服务的近期日志")
    logs.add_argument("service", choices=SERVICES)
    jobs = sub.add_parser("jobs", help="查看或同步岗位来源")
    choices = jobs.add_mutually_exclusive_group()
    choices.add_argument("--source", action="append", metavar="ID")
    choices.add_argument("--all", action="store_true")
    choices.add_argument("--status", action="store_true")
    choices.add_argument("--list-sources", action="store_true")
    return parser.parse_args()


def restore(source, port):
    if STATE.exists() and any(STATE.iterdir()):
        raise ValueError("当前目录已有安装配置，请在未初始化的新克隆中恢复")
    source = source.expanduser().resolve()
    port = available_port(port)
    check_space(False)
    local_archive.verify(source)
    env = read_state(source / "stack.env")
    config = render_config(SOURCE)
    if config != (source / "career.yaml").read_text(encoding="utf-8"):
        raise ValueError("资料服务配置与本次代码不一致，请先检出备份时使用的代码")
    # Do not trust a backup to choose a remote image for the new installation.
    env.pop("NC_LOCAL_IMAGE_PREFIX", None)
    env.pop("NC_LOCAL_IMAGE_TAG", None)
    env.pop("NC_LOCAL_DAILY_JOBS", None)
    env.pop("NC_LOCAL_PUBLIC_ORIGIN", None)
    env["NC_LOCAL_PORT"] = str(port)
    env["NC_LOCAL_PROJECT"] = local_archive.restore_volumes(source)
    STATE.mkdir(mode=0o700, exist_ok=True)
    write_file(STATE / "career.yaml", config, 0o644, first_writer=True)
    write_file(ENV_FILE, encode_state(env), 0o600, first_writer=True)
    if read_state() != env:
        raise ValueError("配置目录出现并发写入，已停止恢复")
    print("已恢复至独立的新安装，原安装未更改。请运行 python3 scripts/local.py up")
    return True


def main():
    args = arguments()
    if args.action in ("status", "logs", "jobs"):
        return execute(args)
    if STATE.resolve() != STATE:
        raise ValueError("本地配置目录不能是符号链接")
    STATE.parent.mkdir(mode=0o700, exist_ok=True)
    # Serialize stack mutations across processes without locking status/logs.
    with (STATE.parent / "local.lock").open("a") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            raise ValueError("本次安装有其他操作正在执行，请稍后再试") from None
        return execute(args)


def execute(args):
    if args.action == "restore":
        return restore(args.directory, args.port)
    if args.action == "up":
        current = read_state() if ENV_FILE.exists() else None
        check_space(args.images or (current and current.get("NC_LOCAL_IMAGE_PREFIX") and not args.build))
        port = available_port(args.port or (int(current["NC_LOCAL_PORT"]) if current else None), current)
        env = initialize(port, args.python_mirror, args.images, args.build, args.daily_jobs, args.public_origin)
    elif args.action == "init":
        env = initialize(args.port, args.python_mirror, daily_jobs=args.daily_jobs, origin=args.public_origin)
    else:
        env = read_state()
    if args.action == "backup":
        local_archive.backup(ROOT, STATE, env, args.directory)
        return True
    if args.action == "init":
        print("本次安装配置已就绪：" + str(STATE))
    elif args.action == "up":
        compose(env, "config", "--quiet")
        options = ["--no-build", "--pull", "missing"] if env.get("NC_LOCAL_IMAGE_PREFIX") else ["--build"]
        print(f"Web 端口 {env['NC_LOCAL_PORT']} 可用。", flush=True)
        compose(env, "up", "--detach", *options, "--wait", "--wait-timeout", "300")
        return status(env)
    elif args.action == "status":
        return status(env)
    elif args.action == "stop":
        compose(env, "stop", "--timeout", "60")
    elif args.action == "logs":
        compose(env, "logs", "--tail", "80", args.service)
    elif args.action == "jobs":
        if args.source:
            options = [part for source in args.source for part in ("--source", source)]
        else:
            options = ["--list-sources" if args.list_sources else "--all" if args.all else "--status"]
        compose(env, "exec", "-T", "web", "npm", "run", "jobs:sync", "--", *options)
    return True


if __name__ == "__main__":
    try:
        sys.exit(0 if main() else 1)
    except subprocess.CalledProcessError as error:
        if "jobs:sync" in error.cmd:
            print(f"岗位命令未全部完成（退出码 {error.returncode}）。请检查上方来源结果或服务错误，运行 python3 scripts/local.py jobs --status 核对。", file=sys.stderr)
            sys.exit(error.returncode)
        print(f"本地启动器：Docker 操作失败（退出码 {error.returncode}），请检查引擎、镜像、卷及剩余空间。", file=sys.stderr)
        sys.exit(1)
    except (OSError, ValueError) as error:
        print(f"本地启动器：{error}", file=sys.stderr)
        sys.exit(1)
