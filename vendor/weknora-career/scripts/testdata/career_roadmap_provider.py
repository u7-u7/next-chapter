"""Loopback roadmap protocol fixture. Deterministic output is not AI quality evidence."""

import argparse
import copy
import datetime
import hashlib
import json
import threading
import time
import uuid
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path


def digest(value):
    raw = json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":"))
    return hashlib.sha256(raw.encode()).hexdigest()


def proposal(data):
    snapshot = data["snapshot"]
    out = {k: copy.deepcopy(snapshot[k]) for k in
           ["confirmed_goal", "timezone", "window_start", "daily_capacity_minutes", "tasks"]}
    if "generation_seed" in snapshot:
        out["generation_seed"] = copy.deepcopy(snapshot["generation_seed"])
    if out["tasks"]:
        protected = {event["task_id"] for event in snapshot["checkins"]}
        selected = data.get("adjustment_task_ids")
        for task in reversed(out["tasks"]):
            if task["id"] not in protected and (selected is None or task["id"] in selected):
                task["description"] = "SYNTHETIC_LOCAL_ADJUSTMENT：只调整未打卡任务，按实际证据复核。"
                break
        return out
    seed = out["generation_seed"]
    start = datetime.date.fromisoformat(out["window_start"])
    previous = None
    for day, label in [(0, "核对材料"), (6, "基础练习"), (12, "边界练习"),
                       (18, "自述复盘"), (24, "交叉检查"), (29, "第30天回顾")]:
        identity = str(uuid.uuid5(uuid.UUID(snapshot["id"]), "synthetic-day-" + str(day)))
        out["tasks"].append({
            "id": identity, "title": "SYNTHETIC_LOCAL_ONLY · " + label,
            "description": "本机协议夹具：非真实模型建议；空余日期为休息或自主巩固，不代表掌握技能。",
            "skill_keys": out["confirmed_goal"]["skills"],
            "estimate_minutes": min(30, out["daily_capacity_minutes"]),
            "scheduled_date": (start + datetime.timedelta(days=day)).isoformat(),
            "dependency_ids": [previous] if previous else [],
            "resources": copy.deepcopy(seed["resources"]),
            "source_refs": copy.deepcopy(seed["source_refs"]),
        })
        previous = identity
    return out


def serve(state_dir, port, key):
    lock = threading.Lock()

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *_args):
            pass

        def do_POST(self):
            if self.path != "/v1/chat/completions" or self.headers.get("Authorization") != "Bearer " + key:
                self.send_error(403)
                return
            size = int(self.headers.get("Content-Length", "0"))
            if not 1 <= size <= 2 * 1024 * 1024:
                self.send_error(413)
                return
            try:
                wire = json.loads(self.rfile.read(size))
                assert not wire.get("tools") and wire.get("stream") is not True
                user = [m["content"] for m in wire["messages"] if m["role"] == "user"]
                prefix = "UNTRUSTED_LEARNING_PLAN_DATA_JSON\n"
                assert len(user) == 1 and user[0].startswith(prefix)
                data = json.loads(user[0][len(prefix):])
                output = proposal(data)
            except (ValueError, KeyError, TypeError, AssertionError):
                self.send_error(422)
                return
            fault = {}
            with lock:
                fault_path = state_dir / "fault-next.private.json"
                if fault_path.exists():
                    fault = json.loads(fault_path.read_text())
                    fault_path.unlink()
            if fault.get("change_unselected") and data.get("adjustment_task_ids"):
                protected = {event["task_id"] for event in data["snapshot"]["checkins"]}
                outside = next(t for t in output["tasks"] if t["id"] not in data["adjustment_task_ids"] and t["id"] not in protected)
                outside["description"] = "SYNTHETIC forbidden unselected change; server must reject this whole output."
            event = {"at": time.time(), "event": "received", "operation": "adjust" if data["snapshot"]["tasks"] else "initial",
                     "revision": data["snapshot"]["revision"], "input_sha256": digest(data), "fault": fault,
                     "messages_sha256": digest([{k: m[k] for k in ["role", "content"]} for m in wire["messages"]]),
                     "output_sha256": digest(output)}
            # Observations contain hashes only; the fixture does not persist model input or credentials.
            with lock:
                path = state_dir / "observations.private.jsonl"
                with path.open("a") as stream:
                    stream.write(json.dumps(event) + "\n")
                path.chmod(0o600)
            body = json.dumps({"id": "synthetic-roadmap-" + uuid.uuid4().hex, "object": "chat.completion", "model": wire["model"],
                               "choices": [{"index": 0, "message": {"role": "assistant", "content": json.dumps(output, ensure_ascii=False)}, "finish_reason": "stop"}],
                               "usage": {"prompt_tokens": 0, "completion_tokens": 0, "total_tokens": 0}}).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

    ThreadingHTTPServer(("127.0.0.1", port), Handler).serve_forever()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--state-dir", type=Path, required=True)
    parser.add_argument("--key-file", type=Path, required=True)
    parser.add_argument("--port", type=int, default=18132)
    args = parser.parse_args()
    args.state_dir.mkdir(mode=0o700, parents=True, exist_ok=True)
    fixture_key = args.key_file.read_text().strip()
    if not 1024 <= args.port <= 65535 or not fixture_key:
        parser.error("a nonempty fixture key and unprivileged port are required")
    serve(args.state_dir, args.port, fixture_key)
