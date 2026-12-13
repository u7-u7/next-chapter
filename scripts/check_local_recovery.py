"""Nightly verification for disposable, synthetic GitHub-hosted installations only."""
import hashlib
import os
from pathlib import Path
import runpy
import subprocess
import sys
import tempfile
import uuid


def run():
    if os.environ.get("GITHUB_ACTIONS") != "true" or os.environ.get("RECOVERY_RUNNER") != "github-hosted":
        raise RuntimeError("仅用于 GitHub 托管的临时验收环境")
    root = Path(__file__).resolve().parents[1]
    smoke = ".github/scripts/local-stack-smoke.py"
    api = runpy.run_path(str(root / smoke))
    user = api["Session"]()
    credentials, identity = user.register()
    # A custom connection stores the definition and dummy key in the same
    # encrypted envelope. GET settings verifies decryption without inference.
    provider = user.request("/api/settings/providers", {
        "clientId": str(uuid.uuid4()), "name": "Synthetic recovery", "baseUrl": "https://archive.invalid/v1",
        "api": "openai-completions", "models": [{"name": "sample", "id": "sample"}],
        "apiKey": "recovery-fixture-" + uuid.uuid4().hex,
    })
    original = api["sample_docx"]("冷备份测试简历。负责分析 synthetic evidence 质量。版本 archivev1。")
    doc = api["upload"](user, original)
    path = api["document_path"](doc)
    version = user.request(path + "/versions?kind=resume")["versions"][0]
    prefix = path + "/versions/" + version["id"]
    old_text = user.request(prefix + "/text?kind=resume")["text"]
    sha = hashlib.sha256(old_text.encode()).hexdigest()
    user.request(path + "/text-versions?kind=resume", {
        "title": doc["title"], "text": "冷备份验证新版本 archivev2。", "expectedRevision": doc["revision"],
        "requestKey": str(uuid.uuid4()), "confirmIndex": True,
    })
    cli = [sys.executable, "scripts/local.py"]
    with tempfile.TemporaryDirectory() as tmp:
        dest = Path(tmp) / "restore"
        dest.mkdir()
        backup = Path(tmp) / "backup"
        with subprocess.Popen(["git", "archive", "HEAD"], cwd=root, stdout=subprocess.PIPE) as archive:
            subprocess.run(["tar", "-x", "-C", dest], stdin=archive.stdout, check=True)
            if archive.wait():
                raise RuntimeError("临时恢复目录创建失败")
        subprocess.run([*cli, "stop"], cwd=root, check=True)
        subprocess.run([*cli, "backup", backup], cwd=root, check=True)
        subprocess.run([*cli, "restore", backup], cwd=dest, check=True)
        def values(folder):
            lines = (folder / ".runtime/local/stack.env").read_text().splitlines()
            return dict(line.split("=", 1) for line in lines)

        before, after = values(root), values(dest)
        assert before["NC_LOCAL_PROJECT"] != after["NC_LOCAL_PROJECT"]
        for key in ("NC_LOCAL_APP_KEY", "NC_LOCAL_SYSTEM_AES_KEY", "NC_LOCAL_DB_PASSWORD"):
            assert before[key] == after[key], "恢复的加密配置与原安装不一致"
        subprocess.run([*cli, "up"], cwd=dest, check=True)
        recovered = runpy.run_path(str(dest / smoke))["Session"]()
        assert recovered.request("/api/auth/login", credentials)["user"]["id"] == identity["id"]
        recovered.scope = user.scope
        assert recovered.request(prefix + "/download?kind=resume", binary=True) == original
        assert recovered.request(prefix + "/text?kind=resume&sha256=" + sha)["text"] == old_text
        assert "archivev2" in recovered.request(path + "/text?kind=resume")["text"]
        settings = recovered.request("/api/settings")
        assert settings["usage"]["requests"] == 0
        connection = next(item for item in settings["providers"] if item["id"] == provider["id"])
        assert connection["name"] == "Synthetic recovery" and connection["configured"]
        print("PASS: independent cold restore, auth, key continuity, historical digest and exact DOCX")
        subprocess.run([*cli, "stop"], cwd=dest, check=True)


if __name__ == "__main__":
    run()
