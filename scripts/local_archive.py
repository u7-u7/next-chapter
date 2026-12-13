"""Offline backup and restore of the four Docker volumes belonging to this checkout."""
from __future__ import annotations

import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import secrets
import subprocess
import tarfile

VOLUMES = ("database", "documents", "queue", "job-cache")
FILES = ("stack.env", "career.yaml") + tuple(name + ".tar" for name in VOLUMES)
HELPER = "redis:7.4-alpine"


def docker(*args, **options):
    return subprocess.run(["docker", *args], check=True, **options)


def output(*args):
    return docker(*args, stdout=subprocess.PIPE, text=True).stdout.strip()


def digest(path):
    checksum = hashlib.sha256()
    with path.open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            checksum.update(block)
    return checksum.hexdigest()


def private_file(path):
    return os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "wb")


def transfer(volume, stream, *, restore):
    # The helper has no network, host bind mount, stack secrets or database client.
    mount = "type=volume,src=" + volume + ",dst=/data,volume-nocopy"
    if not restore:
        mount += ",readonly"
    docker("run", "--rm", "-i", "--network", "none", "--read-only", "--mount", mount,
           "--entrypoint", "tar", HELPER, "-C", "/data", *(["-xpf", "-"] if restore else ["-cpf", "-", "."]),
           stdin=stream if restore else subprocess.DEVNULL, stdout=subprocess.DEVNULL if restore else stream,
           stderr=subprocess.PIPE)


def ensure_stopped(project):
    for name in VOLUMES:
        volume = project + "_" + name
        labels = json.loads(output("volume", "inspect", "--format", "{{json .Labels}}", volume)) or {}
        if labels.get("com.docker.compose.project") != project or labels.get("com.docker.compose.volume") != name:
            raise ValueError("数据卷与当前安装不匹配，已中止")
        if output("ps", "--filter", "volume=" + volume, "--quiet"):
            raise ValueError("冷备份需要停止服务写入，请先运行 python3 scripts/local.py stop")


def inspect_archive(path):
    try:
        with tarfile.open(path, "r:") as data:
            version = None
            for entry in data:
                name = PurePosixPath(entry.name)
                if name.is_absolute() or ".." in name.parts or not (entry.isdir() or entry.isfile()):
                    raise ValueError("备份包含特殊文件或不安全的目录")
                if path.name == "database.tar":
                    if name == PurePosixPath("postmaster.pid"):
                        raise ValueError("数据库未干净停机，请先启动服务再正常停止")
                    if name == PurePosixPath("PG_VERSION") and entry.isfile():
                        version = data.extractfile(entry).read(16).strip()
            if path.name == "database.tar" and version != b"17":
                raise ValueError("数据库卷不完整，或与当前 PostgreSQL 17 不兼容")
    except tarfile.TarError:
        raise ValueError("无法验证备份中的数据卷") from None


def backup(root, state, env, destination):
    target = destination.expanduser().resolve()
    if target == root or root in target.parents:
        raise ValueError("备份含密钥和个人资料，请使用仓库以外的新目录")
    project = env["NC_LOCAL_PROJECT"]
    ensure_stopped(project)
    target.mkdir(mode=0o700)
    for name in ("stack.env", "career.yaml"):
        path = state / name
        if path.is_symlink() or not path.is_file():
            raise ValueError("安装配置不完整或路径不安全")
        with private_file(target / name) as stream:
            stream.write(path.read_bytes())
    for name in VOLUMES:
        path = target / (name + ".tar")
        with private_file(path) as stream:
            transfer(project + "_" + name, stream, restore=False)
        inspect_archive(path)
    ensure_stopped(project)
    manifest = {"format": 1, "architecture": output("info", "--format", "{{.Architecture}}"),
                "sha256": {name: digest(target / name) for name in FILES}}
    # Only a fully written backup gets a manifest.
    with private_file(target / "manifest.json") as stream:
        stream.write(json.dumps(manifest, indent=2).encode())
    print("冷备份已完成，含明文密钥及全部用户数据，请加密保管：" + str(target))


def verify(source):
    for name in (*FILES, "manifest.json"):
        path = source / name
        if path.is_symlink() or not path.is_file():
            raise ValueError("备份文件不完整或路径不安全")
    manifest = json.loads((source / "manifest.json").read_text(encoding="utf-8"))
    if not isinstance(manifest, dict) or manifest.get("format") != 1:
        raise ValueError("无法识别备份格式")
    if manifest.get("sha256") != {name: digest(source / name) for name in FILES}:
        raise ValueError("备份校验失败，未创建数据卷")
    if manifest.get("architecture") != output("info", "--format", "{{.Architecture}}"):
        raise ValueError("物理备份只能在相同 Docker 架构恢复")
    for name in VOLUMES:
        inspect_archive(source / (name + ".tar"))


def restore_volumes(source):
    project = "next-chapter-" + secrets.token_hex(5)
    if (output("volume", "ls", "--filter", "name=^" + project + "_", "--quiet") or
            output("ps", "--all", "--filter", "label=com.docker.compose.project=" + project, "--quiet")):
        raise ValueError("新安装标识与已有资源冲突，未恢复任何数据")
    # A unique ownership label distinguishes freshly created, empty volumes
    # from a concurrent creator's volume. Never extract into an existing volume.
    marker = secrets.token_hex(16)
    for name in VOLUMES:
        volume = project + "_" + name
        docker("volume", "create", "--label", "com.docker.compose.project=" + project,
               "--label", "com.docker.compose.volume=" + name, "--label", "next-chapter.restore=" + marker,
               volume, stdout=subprocess.DEVNULL)
        if output("volume", "inspect", "--format", '{{index .Labels "next-chapter.restore"}}', volume) != marker:
            raise ValueError("数据卷创建冲突，已停止恢复")
        with (source / (name + ".tar")).open("rb") as stream:
            transfer(volume, stream, restore=True)
    return project
