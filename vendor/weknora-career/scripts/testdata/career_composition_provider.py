"""Loopback composition fixture for ordering/rewrite workflow, never model-quality evidence."""

import argparse
import hashlib
import json
import socket
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path


def digest(value):
    return hashlib.sha256(json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":")).encode()).hexdigest()


def proposal(data, operation):
    if operation == "order":
        groups = data["groups"]
        assert groups and any("SYNTHETIC" in m["value"] for g in groups for m in g["members"])
        return {"group_order": [g["id"] for g in reversed(groups)],
                "requirement_links": [{"group_id": g["id"], "requirement_ids": []} for g in groups]}
    blocks = {b["id"]: b for b in data["blocks"]}
    edits = []
    for target in data["targets"]:
        before = target["before_text"]
        assert "SYNTHETIC" in before
        if "测试脚本" in before:
            text = "SYNTHETIC 改写示例：我参与整理测试脚本，并记录 3 个复现步骤；未负责生产发布，也未声称性能提升。"
        elif "PostgreSQL" in before:
            text = "SYNTHETIC 改写示例：我使用 Go 与 PostgreSQL 完成练习；实际环境中的表现仍需验证。"
        else:
            text = before
        units = [u for u in blocks[target["block_id"]]["source_units"] if u["claim_id"] == target["claim_id"]]
        unit = next((u for u in units if u["kind"] == "original_quote"), units[0])
        quote = unit["text"]
        edits.append({"block_id": target["block_id"], "claim_id": target["claim_id"], "proposed_text": text,
                      "evidence_links": [{"start": 0, "end": len(text), "references": [{"unit_id": unit["id"], "start": 0, "end": len(quote), "quote": quote}]}]})
    if data.get("include_rewrite_reason"):
        for edit in edits:
            edit["reason"] = "SYNTHETIC local explanation: clarify the wording while preserving the original scope; semantic support remains unverified."
    return {"edits": edits}


def serve(state_dir, port, key):
    lock = threading.Lock()

    def record(value):
        with lock:
            path = state_dir / "observations.private.jsonl"
            with path.open("a") as stream:
                stream.write(json.dumps({**value, "observed_at": time.time()}) + "\n")
            path.chmod(0o600)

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
                messages = [{"role": m["role"], "content": m["content"]} for m in wire["messages"]]
                user = [m["content"] for m in messages if m["role"] == "user"]
                assert len(user) == 1
                if user[0].startswith("UNTRUSTED_REWRITE_DATA_JSON\n"):
                    prefix, operation = "UNTRUSTED_REWRITE_DATA_JSON\n", "rewrite"
                else:
                    prefix, operation = "UNTRUSTED_COMPOSITION_DATA_JSON\n", "order"
                assert user[0].startswith(prefix)
                data, _ = json.JSONDecoder().raw_decode(user[0][len(prefix):])
                output = proposal(data, operation)
            except (ValueError, KeyError, TypeError, AssertionError, IndexError, StopIteration):
                self.send_error(422)
                return
            fault = {}
            with lock:
                path = state_dir / "fault-next.private.json"
                if path.exists():
                    fault = json.loads(path.read_text())
                    path.unlink()
            if fault.get("omit_reason") and operation == "rewrite":
                for edit in output["edits"]:
                    edit.pop("reason", None)
            event = {"operation": operation, "input_sha256": digest(data), "messages_sha256": digest(messages), "output_sha256": digest(output)}
            record({**event, "event": "received", "fault": fault})
            if fault.get("close_without_response"):
                self.connection.shutdown(socket.SHUT_RDWR)
                self.connection.close()
                record({**event, "event": "closed_without_response"})
                return
            delay = min(40, max(0, float(fault.get("hold_seconds", 0))))
            if delay:
                time.sleep(delay)
            body = json.dumps({"id": "synthetic-composition-" + str(time.time_ns()), "object": "chat.completion", "model": wire["model"],
                               "choices": [{"index": 0, "message": {"role": "assistant", "content": json.dumps(output, ensure_ascii=False)}, "finish_reason": "stop"}],
                               "usage": {"prompt_tokens": 0, "completion_tokens": 0, "total_tokens": 0}}).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            try:
                self.wfile.write(body)
                record({**event, "event": "socket_write_completed"})
            except (BrokenPipeError, ConnectionResetError):
                record({**event, "event": "socket_closed"})

    ThreadingHTTPServer(("127.0.0.1", port), Handler).serve_forever()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--state-dir", type=Path, required=True)
    parser.add_argument("--key-file", type=Path, required=True)
    parser.add_argument("--port", type=int, default=18142)
    args = parser.parse_args()
    args.state_dir.mkdir(mode=0o700, parents=True, exist_ok=True)
    fixture_key = args.key_file.read_text().strip()
    if not 1024 <= args.port <= 65535 or not fixture_key:
        parser.error("a nonempty synthetic key and unprivileged port are required")
    serve(args.state_dir, args.port, fixture_key)
