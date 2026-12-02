#!/usr/bin/env python3
"""Start and manage a complete Next Chapter installation for this checkout."""
from __future__ import annotations

import argparse
import json
import os
from pathlib import Path
import re
import secrets
import socket
import subprocess
import sys
import tempfile
import urllib.request

from career_config import render_config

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


def read_state():
    if not ENV_FILE.is_file() or ENV_FILE.is_symlink():
        raise ValueError("当前克隆尚未初始化，先运行 python3 scripts/local.py up")
    env = dict(line.split("=", 1) for line in ENV_FILE.read_text(encoding="utf-8").splitlines() if line)
    for name, length in KEY_BYTES.items():
        if not re.fullmatch(rf"[a-f0-9]{{{length * 2}}}", env.get(name, "")):
            raise ValueError("stack.env 不完整，请恢复本次安装的备份后重试")
    if not re.fullmatch(r"next-chapter-[a-f0-9]{10}", env.get("NC_LOCAL_PROJECT", "")):
        raise ValueError("stack.env 的 Compose 项目标识无效")
    port_number(env.get("NC_LOCAL_PORT", ""))
    return env


def encode_state(env):
    return "".join(f"{key}={value}\n" for key, value in env.items())


def initialize(port, python_mirror):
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
    if port:
        updates["NC_LOCAL_PORT"] = str(port)
    if python_mirror:
        updates["NC_LOCAL_PYTHON_ARTIFACT_BASE"] = PYTHON_MIRRORS[python_mirror]
    if any(env.get(key) != value for key, value in updates.items()):
        env.update(updates)
        write_file(ENV_FILE, encode_state(env), 0o600)
    # This file contains public settings only; the unprivileged container UID needs read access.
    path = STATE / "career.yaml"
    if not path.is_file() or path.read_text(encoding="utf-8") != config:
        write_file(path, config, 0o644)
    return env


def compose(env, *args, capture=False):
    command = ["docker", "compose", "--project-directory", str(ROOT), "--env-file", str(ENV_FILE),
               "-p", env["NC_LOCAL_PROJECT"], "-f", str(ROOT / "compose.yaml"), *args]
    # The application's native .env and exported NC_LOCAL_* from another checkout do not supply this stack's keys.
    process_env = {k: v for k, v in os.environ.items() if not k.startswith("NC_LOCAL_")}
    return subprocess.run(command, cwd=ROOT, env=process_env, check=True, text=True,
                          stdout=subprocess.PIPE if capture else None).stdout


def status(env):
    output = compose(env, "ps", "--all", "--format", "json", capture=True).strip()
    if output.startswith("["):
        rows = json.loads(output)
    else:
        rows = [json.loads(line) for line in output.splitlines() if line]
    states = {row["Service"]: (row.get("State"), row.get("Health")) for row in rows}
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
    print("下一程已就绪：" + base)
    return True


def arguments():
    parser = argparse.ArgumentParser(description="下一程本地 Docker 工作区")
    sub = parser.add_subparsers(dest="action", required=True)
    for action, label in (("up", "构建并启动全部服务"), ("init", "只准备安装配置")):
        command = sub.add_parser(action, help=label)
        command.add_argument("--port", type=port_number, help="Web 回环端口，首次默认 16200")
        command.add_argument("--python-mirror", choices=tuple(PYTHON_MIRRORS), help="选择并记住解析器依赖的下载源")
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


def main():
    args = arguments()
    env = initialize(args.port, args.python_mirror) if args.action in ("up", "init") else read_state()
    if args.action == "init":
        print("本次安装配置已就绪：" + str(STATE))
    elif args.action == "up":
        compose(env, "config", "--quiet")
        compose(env, "up", "--detach", "--build", "--wait", "--wait-timeout", "300")
        return status(env)
    elif args.action == "status":
        return status(env)
    elif args.action == "stop":
        compose(env, "stop")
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
    except (OSError, ValueError, subprocess.CalledProcessError) as error:
        print(f"本地启动器：{error}", file=sys.stderr)
        sys.exit(1)
