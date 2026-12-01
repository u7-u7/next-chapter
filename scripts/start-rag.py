#!/usr/bin/env python3
"""Prepare or start an isolated Career-compatible RAG dependency for Next Chapter.

The Web/BFF project does not contain the backend fork. Source preparation is
explicit, pinned, and never resets an existing checkout or stops a live service.
"""

from __future__ import annotations

import argparse
from dataclasses import dataclass
import hashlib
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
import time
import urllib.parse
import urllib.request


ROOT = Path(__file__).resolve().parents[1]
BACKEND_REPOSITORY = "https://github.com/u7-u7/weknora-career.git"
BACKEND_COMMIT = "db0955b4ab3518ec62641f974ad4aa9829e0ee56"
CONTAINER = "career-assistant-rag-postgres"
VOLUME = "career-assistant-rag-postgres-data"
IMAGE = "paradedb/paradedb:v0.25.11-pg17"
READER_PORT = 15060
READER_ORIGINAL_SHA256 = "c51c812602ef1e57901f38d79ecf48ec9f84ce44b69349f55f1e625da7a304c1"
READER_MACOS_SHA256 = "cbefcd1f404f5ed3236cdcee43b3407d7a14b223a23ee94d4a7d3cd5dd479698"
MANAGED_SOURCE_RECORD = "next-chapter-source.json"


@dataclass(frozen=True)
class Runtime:
    state: Path
    source: Path
    env_file: Path
    docker_context: str | None = None
    existing_runtime: bool = False

    @property
    def docker(self):
        return ["docker"] + (["--context", self.docker_context] if self.docker_context else [])

    @property
    def identity(self):
        return hashlib.sha256(str(self.state).encode()).hexdigest()[:24]


def default_state():
    legacy = Path.home() / ".local/state/weknora-career/studio-rag"
    if (legacy / "runtime.env").is_file():
        return legacy
    return Path(os.environ.get("XDG_STATE_HOME", str(Path.home() / ".local/state"))) / "next-chapter/rag"


def values(path):
    if not path.exists():
        return {}
    result = {}
    for line in path.read_text().splitlines():
        line = line.strip()
        if not line or line.startswith("#"):
            continue
        key, separator, value = line.removeprefix("export ").partition("=")
        if not separator or not re.fullmatch(r"[A-Za-z_][A-Za-z0-9_]*", key.strip()):
            continue
        value = value.strip()
        if len(value) >= 2 and value[0] == value[-1] == '"':
            value = json.loads(value)
        elif len(value) >= 2 and value[0] == value[-1] == "'":
            value = value[1:-1]
        result[key.strip()] = value
    return result


def private_write(path, text):
    # Replace only the named file; do not follow an existing symlink to secrets.
    fd, temporary = tempfile.mkstemp(prefix="." + path.name + ".", dir=path.parent)
    try:
        with os.fdopen(fd, "w") as out:
            os.fchmod(out.fileno(), 0o600)
            out.write(text)
        os.replace(temporary, path)
    finally:
        if os.path.exists(temporary):
            os.unlink(temporary)


def run(config, command, environment=None, cwd=None):
    descriptor = os.open(config.state / "setup.log", os.O_WRONLY | os.O_CREAT | os.O_APPEND, 0o600)
    with os.fdopen(descriptor, "ab") as log:
        result = subprocess.run(command, cwd=cwd, env=environment, stdout=log, stderr=log)
    if result.returncode:
        raise RuntimeError(f"{Path(command[0]).name} failed; inspect {config.state / 'setup.log'} (private)")


def listening(port):
    try:
        with socket.create_connection(("127.0.0.1", int(port)), timeout=0.3):
            return True
    except OSError:
        return False


def prepare_environment(config):
    path = config.state / "runtime.env"
    result = values(path)
    if result:
        required = ("DB_USER", "DB_NAME", "DB_PASSWORD", "DB_HOST", "DB_PORT", "REDIS_ADDR", "REDIS_PASSWORD",
                    "SERVER_HOST", "SERVER_PORT", "CAREER_PRIVATE_DOCREADER_ADDR", "CAREER_PRIVATE_DOCREADER_TOKEN")
        if any(not result.get(key) for key in required):
            raise RuntimeError("Existing runtime.env is incomplete; it was not overwritten")
        return result
    result = {
        "DB_DRIVER": "postgres", "DB_HOST": "127.0.0.1", "DB_PORT": "65442",
        "DB_USER": "career_rag", "DB_NAME": "career_rag", "DB_PASSWORD": secrets.token_hex(24),
        "RETRIEVE_DRIVER": "postgres", "REDIS_ADDR": "127.0.0.1:6402",
        "REDIS_PASSWORD": secrets.token_hex(24), "REDIS_DB": "0", "STREAM_MANAGER_TYPE": "redis",
        "SERVER_HOST": "127.0.0.1", "SERVER_PORT": "18091", "GIN_MODE": "release",
        "JWT_SECRET": secrets.token_hex(32), "SYSTEM_AES_KEY": secrets.token_hex(16),
        "FRONTEND_BASE_URL": "http://127.0.0.1:16200",
        "STORAGE_TYPE": "local", "LOCAL_STORAGE_BASE_DIR": str(config.state / "files"),
        "CAREER_NATIVE_INDEX_ENABLED": "true", "CAREER_REQUIRE_PERSONAL_API_KEY": "true",
        "CAREER_PRIVATE_DOCREADER_ADDR": f"http://127.0.0.1:{READER_PORT}",
        "CAREER_PRIVATE_DOCREADER_TRANSPORT": "httpv1", "CAREER_PRIVATE_DOCREADER_TOKEN": secrets.token_hex(32),
        "LOG_LEVEL": "warn", "LOG_PATH": str(config.state / "api.log"), "LLM_DEBUG_LOG": "false",
        "DISABLE_REGISTRATION": "false", "WEKNORA_AUTH_DEFAULT_TENANT_MODE": "create_personal",
        "NEO4J_ENABLE": "false", "ENABLE_GRAPH_RAG": "false",
        "WEKNORA_SANDBOX_MODE": "disabled", "WEKNORA_SANDBOX_DOCKER_ENABLED": "false",
        "CONCURRENCY_POOL_SIZE": "2", "WEKNORA_ASYNQ_CORE_CONCURRENCY": "2",
        "WEKNORA_ASYNQ_POSTPROCESS_CONCURRENCY": "1", "WEKNORA_ASYNQ_ENRICHMENT_CONCURRENCY": "1",
        "WEKNORA_ASYNQ_MAINTENANCE_CONCURRENCY": "1", "WEKNORA_ASYNQ_SHARED_CONCURRENCY": "1",
        "WEKNORA_WIKI_ASYNQ_CONCURRENCY": "1", "GOMAXPROCS": "2", "GOMEMLIMIT": "2GiB",
    }
    private_write(path, "".join(f"{key}={value}\n" for key, value in result.items()))
    return result


def write_application_environment(config, runtime):
    current = values(config.env_file)
    quote = lambda value: urllib.parse.quote(value, safe="")
    expected = {
        "RAG_BASE_URL": f"http://{runtime['SERVER_HOST']}:{runtime['SERVER_PORT']}",
        "DATABASE_URL": f"postgresql://{quote(runtime['DB_USER'])}:{quote(runtime['DB_PASSWORD'])}@{runtime['DB_HOST']}:{runtime['DB_PORT']}/{quote(runtime['DB_NAME'])}",
        "APP_ENCRYPTION_KEY": current.get("APP_ENCRYPTION_KEY") or secrets.token_hex(32),
    }
    for key, value in expected.items():
        if key in current and current[key] != value:
            raise RuntimeError(f"Existing {key} belongs to another configuration; it was not overwritten. For an external RAG service, configure .env directly instead.")
    additions = {key: value for key, value in expected.items() if key not in current}
    if additions:
        original = config.env_file.read_text() if config.env_file.exists() else ""
        if original and not original.endswith("\n"):
            original += "\n"
        private_write(config.env_file, original + "".join(f"{key}={value}\n" for key, value in additions.items()))
    print("Private application environment is ready; existing model keys were preserved and no values were printed.", flush=True)



def managed_source_record():
    return {"manager": "next-chapter-rag-starter", "repository": BACKEND_REPOSITORY, "baseline": BACKEND_COMMIT}


def is_managed_source(config):
    expected = ROOT / ".runtime/weknora"
    if config.source != expected or not (config.source / ".git").is_dir() or (config.source / ".git").is_symlink():
        return False
    try:
        record = json.loads((config.source / ".git" / MANAGED_SOURCE_RECORD).read_text())
        return record == managed_source_record()
    except (OSError, ValueError):
        return False


def ensure_reader_macos_compatibility(config):
    if sys.platform != "darwin":
        return
    reader = config.source / "docreader/private_service.py"
    original = reader.read_bytes()
    digest = hashlib.sha256(original).hexdigest()
    if digest == READER_MACOS_SHA256:
        return
    patch = ROOT / "integrations/reader-macos.patch"
    if digest != READER_ORIGINAL_SHA256:
        raise RuntimeError("The macOS reader source is not an exact known revision. No patch was applied; review the source and integrations/reader-macos.patch or use a compatible Linux reader/RAG service.")
    if not is_managed_source(config):
        raise RuntimeError("The pinned reader has a known macOS RLIMIT_AS incompatibility. This is an external or unrecorded checkout and was not modified. Review/apply integrations/reader-macos.patch yourself, use --prepare-source-only for a new managed .runtime/weknora copy, or connect an external Linux reader/RAG service.")
    if reader.is_symlink() or reader.resolve() != reader:
        raise RuntimeError("The managed reader path resolves outside its recorded source file; it was not modified")
    if not patch.is_file():
        raise RuntimeError("The tracked integrations/reader-macos.patch is missing; the managed reader was not modified")
    backup = config.state / "reader-macos.original.py"
    if backup.exists() and backup.read_bytes() != original:
        raise RuntimeError("An earlier reader source backup differs; it was not overwritten")
    run(config, ["git", "-C", str(config.source), "--work-tree=" + str(config.source), "apply", "--check", "--include=docreader/private_service.py", str(patch)])
    if not backup.exists():
        private_write(backup, original.decode("utf-8"))
    run(config, ["git", "-C", str(config.source), "--work-tree=" + str(config.source), "apply", "--include=docreader/private_service.py", str(patch)])
    if hashlib.sha256(reader.read_bytes()).hexdigest() != READER_MACOS_SHA256:
        raise RuntimeError("The managed macOS reader patch did not produce the exact validated source; startup was stopped")
    print("Applied the known macOS reader compatibility patch to the recorded managed copy; Linux address-space limits and other parser limits remain in place.", flush=True)


def prepare_source(config, allowed):
    if not config.source.exists():
        if not allowed:
            raise RuntimeError("Backend source is missing. Supply --source /path/to/compatible/fork, WEKNORA_SOURCE, or explicitly use --prepare-source.")
        config.source.parent.mkdir(parents=True, exist_ok=True)
        temporary = Path(tempfile.mkdtemp(prefix=".weknora-prepare-", dir=config.source.parent))
        try:
            print("Fetching the pinned external RAG backend source…", flush=True)
            run(config, ["git", "init", "--quiet", str(temporary)])
            run(config, ["git", "-C", str(temporary), "remote", "add", "origin", BACKEND_REPOSITORY])
            run(config, ["git", "-C", str(temporary), "fetch", "--depth", "1", "origin", BACKEND_COMMIT])
            run(config, ["git", "-C", str(temporary), "checkout", "--quiet", "--detach", BACKEND_COMMIT])
            if config.source == ROOT / ".runtime/weknora":
                private_write(temporary / ".git" / MANAGED_SOURCE_RECORD, json.dumps(managed_source_record()) + "\n")
            temporary.rename(config.source)
        finally:
            if temporary.exists():
                shutil.rmtree(temporary)
    required = ("go.mod", "config/config.yaml", "migrations", "docreader/private_service.py",
                "internal/router/routes_career_knowledge.go", "internal/router/routes_career_documents.go")
    if any(not (config.source / name).exists() for name in required):
        raise RuntimeError("The source is not the required Career-compatible RAG backend; unmodified upstream WeKnora is not interchangeable with this adapter")
    revision = subprocess.run(["git", "-C", str(config.source), "rev-parse", "HEAD"], capture_output=True, text=True)
    if allowed and (revision.returncode or revision.stdout.strip() != BACKEND_COMMIT):
        raise RuntimeError("Existing --prepare-source checkout is not at the pinned baseline; it was not reset. Use an explicit --source for a separately validated checkout.")
    if not allowed and (revision.returncode or revision.stdout.strip() != BACKEND_COMMIT):
        print("Note: the selected backend differs from the pinned baseline; API compatibility must be verified separately.", flush=True)
    if is_managed_source(config):
        ensure_reader_macos_compatibility(config)


def find_go(config):
    required = re.search(r"(?m)^go\s+(\d+)\.(\d+)(?:\.(\d+))?", (config.source / "go.mod").read_text())
    minimum = tuple(int(value or 0) for value in required.groups()) if required else (1, 26, 0)
    cached = Path.home() / ".cache/weknora-career/toolchains/go1.26.0/go/bin/go"
    candidates = [os.environ.get("RAG_GO_BINARY"), shutil.which("go"), str(cached)]
    for candidate in dict.fromkeys(value for value in candidates if value):
        if not Path(candidate).is_file():
            continue
        result = subprocess.run([candidate, "version"], capture_output=True, text=True, timeout=10, env=dict(os.environ, GOTOOLCHAIN="local"))
        version = re.search(r"\bgo(\d+)\.(\d+)(?:\.(\d+))?\b", result.stdout)
        if not result.returncode and version and tuple(int(value or 0) for value in version.groups()) >= minimum:
            return candidate
    raise RuntimeError("A suitable Go toolchain (baseline: Go 1.26+) is required on PATH or via RAG_GO_BINARY. The starter does not install or upgrade Go.")


def build_api(config):
    go = find_go(config)
    directory = config.state / "bin"
    directory.mkdir(exist_ok=True, mode=0o700)
    binary = directory / "rag-service"
    temporary = directory / (".rag-service-" + secrets.token_hex(6))
    environment = dict(os.environ, GOTOOLCHAIN="local", GOMAXPROCS="2")
    print("Building the external RAG backend into the private runtime…", flush=True)
    try:
        run(config, [go, "build", "-p", "2", "-tags", "career_native_index", "-o", str(temporary), "./cmd/server"], environment, config.source)
        os.replace(temporary, binary)
    finally:
        if temporary.exists():
            temporary.unlink()
    return binary


def inspect_json(config, arguments):
    result = subprocess.run(config.docker + arguments, capture_output=True, text=True)
    if result.returncode:
        missing = result.stderr.lower()
        if any(message in missing for message in ("no such container", "no such volume", "no such object")):
            return None
        raise RuntimeError("Docker resource inspection failed; existing ownership was not assumed absent")
    entries = json.loads(result.stdout)
    if not isinstance(entries, list) or len(entries) != 1:
        raise RuntimeError("Docker resource inspection did not identify exactly one resource")
    return entries[0]


def validate_owner(config, info):
    labels = info.get("Labels") if "Labels" in info else info.get("Config", {}).get("Labels")
    labels = labels or {}
    if labels.get("career-assistant.rag") != "owned":
        raise RuntimeError("The requested Docker resource is not owned by this RAG project; nothing was changed")
    if labels.get("next-chapter.runtime") not in (None, config.identity):
        raise RuntimeError("The Docker resource belongs to another private RAG state directory")
    if not labels.get("next-chapter.runtime") and not config.existing_runtime:
        raise RuntimeError("Legacy Docker ownership cannot be matched without its existing runtime.env; restore that private state instead of creating new credentials")


def start_postgres(config, runtime):
    if runtime["DB_HOST"] != "127.0.0.1":
        raise RuntimeError("This starter only manages loopback PostgreSQL. For an external database/RAG service, configure the application .env directly.")
    run(config, config.docker + ["info", "--format", "{{.ServerVersion}}"])
    existing = inspect_json(config, ["container", "inspect", CONTAINER])
    if existing:
        validate_owner(config, existing)
        configured = dict(value.split("=", 1) for value in existing["Config"].get("Env", []) if "=" in value)
        correct_credentials = all(configured.get("POSTGRES_" + target) == runtime["DB_" + source] for source, target in (("USER", "USER"), ("NAME", "DB"), ("PASSWORD", "PASSWORD")))
        bindings = existing.get("HostConfig", {}).get("PortBindings", {}).get("5432/tcp", [])
        correct_port = bindings == [{"HostIp": "127.0.0.1", "HostPort": runtime["DB_PORT"]}]
        correct_mount = any(item.get("Name") == VOLUME and item.get("Destination") == "/var/lib/postgresql/data" for item in existing.get("Mounts", []))
        if existing["Config"].get("Image") != IMAGE or not correct_credentials or not correct_port or not correct_mount:
            raise RuntimeError("Existing RAG PostgreSQL configuration does not match this private runtime; it was not started or replaced")
        run(config, config.docker + ["start", CONTAINER])
    else:
        volume = inspect_json(config, ["volume", "inspect", VOLUME])
        if volume:
            validate_owner(config, volume)
        if listening(runtime["DB_PORT"]):
            raise RuntimeError("The requested PostgreSQL port is already in use by another listener")
        labels = ["--label", "career-assistant.rag=owned", "--label", "next-chapter.runtime=" + config.identity]
        run(config, config.docker + ["volume", "create"] + labels + [VOLUME])
        env_file = config.state / "postgres.private.env"
        private_write(env_file, "".join(f"POSTGRES_{target}={runtime['DB_' + source]}\n" for source, target in (("USER", "USER"), ("PASSWORD", "PASSWORD"), ("NAME", "DB"))))
        run(config, config.docker + ["run", "-d", "--name", CONTAINER] + labels + ["--memory", "2g", "--cpus", "2", "--env-file", str(env_file), "-p", f"127.0.0.1:{runtime['DB_PORT']}:5432", "--mount", "type=volume,source=" + VOLUME + ",target=/var/lib/postgresql/data", IMAGE])
    for _ in range(90):
        ready = subprocess.run(config.docker + ["exec", CONTAINER, "pg_isready", "-h", "127.0.0.1", "-U", runtime["DB_USER"], "-d", runtime["DB_NAME"]], capture_output=True)
        if ready.returncode == 0:
            return
        time.sleep(1)
    raise RuntimeError("Isolated ParadeDB did not become ready")


def redis_ready(port, password):
    try:
        with socket.create_connection(("127.0.0.1", port), timeout=1) as connection:
            with connection.makefile("rb") as response:
                for command in (("AUTH", password), ("PING",)):
                    encoded = [value.encode() for value in command]
                    message = f"*{len(encoded)}\r\n".encode() + b"".join(f"${len(value)}\r\n".encode() + value + b"\r\n" for value in encoded)
                    connection.sendall(message)
                    if response.readline(512) != (b"+OK\r\n" if command[0] == "AUTH" else b"+PONG\r\n"):
                        return False
                return True
    except OSError:
        return False


def start_redis(config, runtime):
    host, port = runtime["REDIS_ADDR"].rsplit(":", 1)
    if host != "127.0.0.1":
        raise RuntimeError("The local starter requires loopback Redis")
    port = int(port)
    if listening(port):
        if not redis_ready(port, runtime["REDIS_PASSWORD"]):
            raise RuntimeError("The Redis port is occupied but does not authenticate with this runtime; no process was changed")
        return
    redis = shutil.which("redis-server")
    if not redis:
        raise RuntimeError("Install Redis 7+ separately and expose redis-server on PATH; this starter does not install global dependencies")
    (config.state / "redis").mkdir(exist_ok=True, mode=0o700)
    path = config.state / "redis.private.conf"
    quote = lambda value: json.dumps(str(value))
    private_write(path, f"bind 127.0.0.1\nport {port}\nprotected-mode yes\nrequirepass {runtime['REDIS_PASSWORD']}\n"
                  f"dir {quote(config.state / 'redis')}\ndaemonize yes\npidfile {quote(config.state / 'redis.pid')}\nlogfile {quote(config.state / 'redis.log')}\nappendonly yes\n")
    run(config, [redis, str(path)])
    for _ in range(30):
        if redis_ready(port, runtime["REDIS_PASSWORD"]):
            return
        time.sleep(0.2)
    raise RuntimeError("Private Redis did not authenticate successfully")


def prepare_config(config):
    links = [(source, config.state / source.name) for source in (config.source / "config").iterdir() if source.name != "config.yaml"]
    links.append((config.source / "migrations", config.state / "migrations"))
    for source, target in links:
        if (target.exists() or target.is_symlink()) and (not target.is_symlink() or target.resolve() != source.resolve()):
            raise RuntimeError("Private config/migrations already reference another source or custom files; they were not overwritten. Keep the original --source or reconcile a separate runtime explicitly.")
    text = (config.source / "config/config.yaml").read_text()
    for name in ("career_generation", "career_rewrite_generation", "career_interview_generation",
                 "career_roadmap_generation", "career_answer", "career_agent", "career_embedding"):
        pattern = re.compile(r"(?m)^" + name + r":.*(?:\n(?![A-Za-z_][A-Za-z0-9_]*:).*)*")
        block = name + ': {"enabled": false, "allowed_model_ids": [], "timeout_seconds": 30}'
        text = pattern.sub(lambda _: block, text) if pattern.search(text) else text.rstrip() + "\n\n" + block + "\n"
    private_write(config.state / "config.yaml", text)
    for source, target in links:
        if not target.exists() and not target.is_symlink():
            target.symlink_to(source, target_is_directory=source.is_dir())


def reader_ready(runtime):
    address = runtime["CAREER_PRIVATE_DOCREADER_ADDR"]
    target = urllib.parse.urlsplit(address)
    if target.scheme not in ("http", "https") or target.username or target.password:
        raise RuntimeError("The private reader address is invalid")
    if target.scheme == "http" and target.hostname not in ("127.0.0.1", "localhost", "::1"):
        raise RuntimeError("The private reader requires loopback HTTP or HTTPS")
    request = urllib.request.Request(address.rstrip("/") + "/health", headers={"Authorization": "Bearer " + runtime["CAREER_PRIVATE_DOCREADER_TOKEN"]})
    # No ambient proxy or cross-host redirect may receive the private token.
    class NoRedirect(urllib.request.HTTPRedirectHandler):
        def redirect_request(self, *_args, **_kwargs):
            return None
    try:
        with urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect()).open(request, timeout=2) as response:
            result = json.load(response)
            return response.status == 200 and result == {"service": "career-private-docreader/v2", "ready": True}
    except (OSError, ValueError):
        return False


def start_reader(config, runtime):
    if reader_ready(runtime):
        return
    target = urllib.parse.urlsplit(runtime["CAREER_PRIVATE_DOCREADER_ADDR"])
    if target.scheme != "http" or target.hostname != "127.0.0.1" or target.port != READER_PORT:
        raise RuntimeError("The existing reader configuration is not the new managed loopback reader. Its address/token were preserved; restore that external reader separately.")
    if listening(READER_PORT):
        raise RuntimeError("The private reader port is occupied by a listener that did not pass authenticated health; no process was changed")
    ensure_reader_macos_compatibility(config)
    # Preserve the virtualenv interpreter path: resolve() would follow its
    # symlink to the base Python and discard the virtualenv site-packages.
    python = Path(os.environ.get("RAG_READER_PYTHON", str(config.source / "docreader/.venv/bin/python"))).expanduser().absolute()
    if not python.is_file():
        raise RuntimeError("Prepare the backend docreader virtual environment first, or set RAG_READER_PYTHON; see docs/RAG_SETUP.md")
    environment = {key: value for key, value in os.environ.items() if key in ("PATH", "HOME", "TMPDIR", "LANG", "LC_ALL", "TZ", "SYSTEMROOT")}
    environment.update(CAREER_PRIVATE_DOCREADER_TOKEN=runtime["CAREER_PRIVATE_DOCREADER_TOKEN"], PYTHONDONTWRITEBYTECODE="1", PYTHONUNBUFFERED="1")
    log = os.open(config.state / "reader.log", os.O_WRONLY | os.O_CREAT | os.O_APPEND, 0o600)
    with os.fdopen(log, "ab") as output:
        process = subprocess.Popen([str(python), str(config.source / "docreader/private_service.py"), "--host", "127.0.0.1", "--port", str(READER_PORT)], cwd=config.source, env=environment, stdout=output, stderr=output, start_new_session=True)
    private_write(config.state / "reader.pid", str(process.pid) + "\n")
    for _ in range(60):
        if process.poll() is not None:
            raise RuntimeError("Private reader exited; check reader.log and its Python dependencies")
        if reader_ready(runtime):
            return
        time.sleep(0.5)
    raise RuntimeError("Private reader did not become ready; its process was not replaced or restarted")


def api_already_running(config, runtime):
    port = int(runtime["SERVER_PORT"])
    if not listening(port):
        return False
    pid_file = config.state / "api.pid"
    if not pid_file.is_file() or not pid_file.read_text().strip().isdigit():
        raise RuntimeError("The API port is occupied without this runtime's process record; no listener was stopped")
    command = subprocess.run(["ps", "-p", pid_file.read_text().strip(), "-o", "command="], capture_output=True, text=True)
    executable = command.stdout.strip()
    own_binary = config.state / "bin/rag-service"
    # Recognize the earlier explicitly recorded local process only for reuse.
    # It is never a build input and is not required for a fresh installation.
    legacy_binary = config.state.parent / "studio/bin/career-studio"
    if command.returncode or executable not in (str(own_binary), str(legacy_binary)):
        raise RuntimeError("The API listener cannot be matched to this runtime; no process was changed")
    try:
        with urllib.request.urlopen(f"http://127.0.0.1:{port}/health", timeout=2) as response:
            if response.status == 200:
                return True
    except OSError:
        pass
    raise RuntimeError("The recorded API listener is not healthy; inspect its logs without automatically replacing it")


def start_api(config, runtime, binary):
    if listening(runtime["SERVER_PORT"]):
        raise RuntimeError("The RAG API port became occupied; no listener was stopped")
    environment = dict(os.environ, **runtime, ENV_FILE=str(config.state / "runtime.env"))
    log = os.open(config.state / "api-process.log", os.O_WRONLY | os.O_CREAT | os.O_APPEND, 0o600)
    with os.fdopen(log, "ab") as output:
        process = subprocess.Popen([str(binary)], cwd=config.state, env=environment, stdout=output, stderr=output, start_new_session=True)
    private_write(config.state / "api.pid", str(process.pid) + "\n")
    for _ in range(120):
        if process.poll() is not None:
            raise RuntimeError("RAG API exited; inspect api-process.log")
        try:
            with urllib.request.urlopen(f"http://127.0.0.1:{runtime['SERVER_PORT']}/health", timeout=1) as response:
                if response.status == 200:
                    return
        except OSError:
            pass
        time.sleep(0.5)
    raise RuntimeError("RAG API did not become healthy within the migration window")


def arguments():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source", type=Path, default=Path(os.environ.get("WEKNORA_SOURCE", str(ROOT / ".runtime/weknora"))), help="Compatible external backend checkout (or WEKNORA_SOURCE)")
    parser.add_argument("--prepare-source", action="store_true", help="Fetch the pinned backend fork if --source does not exist, then continue startup; never reset an existing checkout")
    parser.add_argument("--prepare-source-only", action="store_true", help="Only fetch/verify the pinned external source; do not write .env, build, or start services")
    parser.add_argument("--state-dir", type=Path, default=default_state(), help="Private runtime directory; recognizes existing earlier runtime state")
    parser.add_argument("--env-file", type=Path, default=ROOT / ".env", help="Application environment file; only missing RAG/database/encryption values are appended")
    parser.add_argument("--docker-context", default=None, help="Optional Docker context; otherwise use the user's current Docker configuration")
    parser.add_argument("--prepare-env-only", action="store_true", help="Only generate private configuration; do not clone, build, connect to Docker, or start services")
    options = parser.parse_args()
    if options.prepare_env_only and (options.prepare_source or options.prepare_source_only):
        parser.error("--prepare-env-only cannot be combined with source preparation")
    return options


def main():
    options = arguments()
    os.umask(0o077)
    state = options.state_dir.expanduser().resolve()
    config = Runtime(state, options.source.expanduser().resolve(), options.env_file.expanduser().resolve(), options.docker_context, (state / "runtime.env").is_file())
    config.state.mkdir(parents=True, exist_ok=True, mode=0o700)
    if config.state.stat().st_mode & 0o077:
        raise RuntimeError("The runtime directory must be private (mode 0700)")
    if options.prepare_source_only:
        prepare_source(config, True)
        print("Pinned external backend source is ready; no services or application environment were changed.", flush=True)
        return
    (config.state / "files").mkdir(exist_ok=True, mode=0o700)
    runtime = prepare_environment(config)
    write_application_environment(config, runtime)
    if options.prepare_env_only:
        return
    if api_already_running(config, runtime):
        print("The recorded RAG API is healthy. Existing API, reader address, token, and processes were preserved.", flush=True)
        return
    prepare_source(config, options.prepare_source)
    reader = urllib.parse.urlsplit(runtime["CAREER_PRIVATE_DOCREADER_ADDR"])
    if sys.platform == "darwin" and reader.hostname == "127.0.0.1" and reader.port == READER_PORT and not reader_ready(runtime):
        ensure_reader_macos_compatibility(config)
    binary = build_api(config)
    prepare_config(config)
    start_postgres(config, runtime)
    start_redis(config, runtime)
    start_reader(config, runtime)
    start_api(config, runtime, binary)
    print(f"Private RAG API ready at http://127.0.0.1:{runtime['SERVER_PORT']}; authenticated publish/search and isolation still require verification.", flush=True)


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, KeyError, RuntimeError, subprocess.TimeoutExpired) as error:
        print("RAG startup failed: " + str(error), file=sys.stderr)
        sys.exit(1)
