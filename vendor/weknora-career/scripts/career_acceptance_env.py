#!/usr/bin/env python3
"""Create reusable local synthetic-acceptance credentials outside the checkout."""
import argparse
import os
from pathlib import Path
import secrets
import stat


def acceptance_values(state, container_stack=False):
    values = {
        "DB_DRIVER": "postgres", "DB_HOST": "127.0.0.1", "DB_PORT": "65433",
        "DB_USER": "career_acceptance", "DB_NAME": "career_acceptance",
        "DB_PASSWORD": secrets.token_hex(24), "RETRIEVE_DRIVER": "postgres",
        "REDIS_ADDR": "127.0.0.1:6397", "REDIS_PORT": "6397",
        "REDIS_PASSWORD": secrets.token_hex(24), "REDIS_DB": "0",
        "STREAM_MANAGER_TYPE": "redis", "GIN_MODE": "release",
        "SERVER_HOST": "127.0.0.1", "SERVER_PORT": "18080",
        "FRONTEND_BASE_URL": "http://127.0.0.1:16173",
        "JWT_SECRET": secrets.token_hex(32), "SYSTEM_AES_KEY": secrets.token_hex(16),
        "STORAGE_TYPE": "local", "LOCAL_STORAGE_BASE_DIR": str(state / "files"),
        "CAREER_PRIVATE_DOCREADER_ADDR": "http://127.0.0.1:15052",
        "CAREER_PRIVATE_DOCREADER_TRANSPORT": "httpv1",
        "CAREER_PRIVATE_DOCREADER_TOKEN": secrets.token_hex(32),
        "LOG_LEVEL": "info", "LOG_PATH": str(state / "api.log"),
        "LLM_DEBUG_LOG": "false", "DISABLE_REGISTRATION": "false",
        "NEO4J_ENABLE": "false", "ENABLE_GRAPH_RAG": "false",
        "WEKNORA_SANDBOX_MODE": "disabled", "WEKNORA_SANDBOX_DOCKER_ENABLED": "false",
        "CONCURRENCY_POOL_SIZE": "2", "WEKNORA_ASYNQ_CORE_CONCURRENCY": "2",
        "WEKNORA_ASYNQ_POSTPROCESS_CONCURRENCY": "1",
        "WEKNORA_ASYNQ_ENRICHMENT_CONCURRENCY": "1",
        "WEKNORA_ASYNQ_MAINTENANCE_CONCURRENCY": "1",
        "WEKNORA_ASYNQ_SHARED_CONCURRENCY": "1", "WEKNORA_WIKI_ASYNQ_CONCURRENCY": "1",
    }
    if container_stack:
        # Separate host ports keep the container rehearsal independent of an
        # already running host API/frontend and their acceptance infrastructure.
        values.update({"CAREER_ACCEPTANCE_LAYOUT": "full-container-v1",
                       "DB_PORT": "65435", "REDIS_PORT": "6399",
                       "REDIS_ADDR": "127.0.0.1:6399", "SERVER_PORT": "18082",
                       "FRONTEND_BASE_URL": "http://127.0.0.1:16175"})
    return values


def prepare(state, container_stack=False):
    state = state.expanduser().resolve()
    checkout = Path(__file__).resolve().parents[1]
    if "\n" in str(state) or "\r" in str(state):
        raise ValueError("Acceptance state path cannot contain line breaks")
    if state == checkout or checkout in state.parents:
        raise ValueError("Acceptance state must be outside the source checkout")
    state.mkdir(parents=True, exist_ok=True, mode=0o700)
    if stat.S_IMODE(state.stat().st_mode) & 0o077:
        raise ValueError("Acceptance state directory must be private (mode 0700)")
    target = state / "runtime.env"
    if target.exists():
        if target.is_symlink() or not target.is_file() or stat.S_IMODE(target.stat().st_mode) & 0o077:
            raise ValueError("Existing acceptance environment must be a private regular file")
        values = dict(line.split("=", 1) for line in target.read_text(encoding="utf-8").splitlines() if "=" in line and not line.startswith("#"))
        required = ("DB_USER", "DB_NAME", "DB_PASSWORD", "REDIS_PASSWORD", "JWT_SECRET", "SYSTEM_AES_KEY", "CAREER_PRIVATE_DOCREADER_TOKEN")
        if any(not values.get(key) for key in required) or len(values["SYSTEM_AES_KEY"].encode("utf-8")) != 32:
            raise ValueError("Existing acceptance identity is incomplete; credentials were not replaced")
        if container_stack and values.get("CAREER_ACCEPTANCE_LAYOUT") != "full-container-v1":
            raise ValueError("Use a separate state directory for the full container rehearsal")
        return target
    values = acceptance_values(state, container_stack)
    if any("\n" in value or "\r" in value for value in values.values()):
        raise ValueError("Acceptance environment cannot contain multiline values")
    # A rerun must retain encryption/signing keys and database identity.
    fd = os.open(target, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "w", encoding="utf-8") as out:
        for key, value in values.items():
            out.write(f"{key}={value}\n")
    (state / "files").mkdir(mode=0o700, exist_ok=True)
    return target


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--state-dir", type=Path, default=Path(os.environ.get("XDG_STATE_HOME", Path.home() / ".local/state")) / "weknora-career/acceptance")
    parser.add_argument("--container-stack", action="store_true", help="Use independent host ports for the full container rehearsal")
    args = parser.parse_args()
    try:
        result = prepare(args.state_dir, args.container_stack)
    except (OSError, ValueError) as error:
        parser.exit(2, f"Acceptance configuration unavailable: {error}\n")
    print(f"Private acceptance environment ready: {result}")
