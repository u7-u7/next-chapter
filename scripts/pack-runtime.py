"""Build a platform-independent Web/API archive without credentials, user files or node_modules."""
import argparse
import json
from pathlib import Path
import shutil
import subprocess
import tarfile
import tempfile

ROOT = Path(__file__).resolve().parents[1]


def pack(output):
    with tempfile.TemporaryDirectory() as directory:
        stage = Path(directory)
        subprocess.run(["npm", "run", "build"], check=True, cwd=ROOT)
        subprocess.run([str(ROOT / "node_modules/.bin/tsc"), "-p", "server/tsconfig.runtime.json",
                        "--outDir", str(stage)], check=True, cwd=ROOT)
        for location in ["dist/web", "server/assets/fonts", "server/assets/geography", "server/migrations"]:
            for path in (ROOT / location).rglob("*"):
                if (path.is_symlink() or not path.is_file() or path.name.startswith(".")
                        or path.suffix.lower() not in {".html", ".css", ".js", ".woff2", ".ttf", ".png", ".svg",
                                                       ".webmanifest", ".json", ".txt", ".md", ".sql"}):
                    continue
                if location == "server/migrations" and (path.suffix != ".sql" or not path.name[:3].isdigit()):
                    continue
                if location == "server/assets/fonts" and path.suffix not in {".txt", ".ttf", ".woff2"}:
                    continue
                if location == "server/assets/geography" and path.name not in {"china-pca.json", "district-aliases.json", "SOURCE.json", "LICENSE-modood.txt"}:
                    continue
                target = stage / path.relative_to(ROOT)
                target.parent.mkdir(parents=True, exist_ok=True)
                shutil.copyfile(path, target)
        for filename in ["package-lock.json", "LICENSE", "THIRD_PARTY_NOTICES.md"]:
            shutil.copyfile(ROOT / filename, stage / filename)
        package = json.loads((ROOT / "package.json").read_text())
        package["scripts"] = {"start": "node server/src/index.js", "jobs:sync": "node scripts/sync-opportunities.js",
                              "jobs:migrate": "node scripts/migrate-opportunities.js"}
        (stage / "package.json").write_text(json.dumps(package, indent=2) + "\n")
        with tarfile.open(output, "x:gz") as archive:
            for item in sorted(stage.iterdir()):
                archive.add(item, arcname=item.name)
    print("Web/API 发布包已生成", output)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description="生成适用于现有 Career 后端的 Node 24 Web/API 包")
    parser.add_argument("output", type=Path)
    pack(parser.parse_args().output)
