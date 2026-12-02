"""Loopback-only interview protocol fixture; outputs are not model-quality evidence."""

import argparse
import hashlib
import json
import socket
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path


def digest(value):
    raw = json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":"))
    return hashlib.sha256(raw.encode()).hexdigest()


def answer_reference(answer, unicode_slice=False):
    text = answer["text"]
    start = text.index("😀") if unicode_slice and "😀" in text else 0
    end = min(len(text), start + (3 if unicode_slice else 18))
    return {"answer_id": answer["id"], "start": start, "end": end, "quote": text[start:end]}


def result_for(data):
    mode = data["mode"]
    labels = {"tech": "技术面试", "project": "项目深挖", "behavior": "行为面试", "hr": "HR 面试"}
    label = labels[mode]
    answers = [m for m in data["transcript"] if m["role"] == "user" and m["kind"] == "answer" and m["text"].strip()]
    if data["operation"] == "review":
        dimensions = []
        for name, score in [("relevance", 0), ("reasoning", 2), ("evidence_specificity", None), ("communication", 3)]:
            assessed = bool(answers) and score is not None
            dimensions.append({"id": name, "status": "assessed" if assessed else "insufficient_evidence", "score": score if assessed else None,
                               "assessment": "合成夹具的主观复盘展示样例，不是能力或模型质量结论。",
                               "evidence": [answer_reference(answers[-1])] if assessed else [],
                               "improvement": "仅核对实际回答和引用；请勿将夹具分值用于评估。"})
        return {"rubric_version": "interview-subjective-evidence-v1", "assessment_kind": "model_subjective", "dimensions": dimensions}
    if data["operation"] == "followup":
        assert answers and data["transcript"][-1]["id"] == answers[-1]["id"]
        return {"text": "【本机合成夹具 / " + label + " / 追问】请补充你刚才回答中的边界与复现步骤。<b>这里只是文字</b>",
                "source_references": [], "answer_references": [answer_reference(answers[-1], True)]}
    assert data["operation"] == "question"
    source = next(s for s in data["sources"] if s["kind"] == "resume")
    end = min(20, len(source["text"]))
    return {"text": "【本机合成夹具 / " + label + " / 首题】请只根据材料说明你的参与范围，不补充材料中没有的事实。<b>这里只是文字</b>",
            "source_references": [{"source_id": source["id"], "start": 0, "end": end, "quote": source["text"][:end]}], "answer_references": []}


def serve(state_dir, port, key):
    lock = threading.Lock()

    def record(value):
        with lock:
            path = state_dir / "observations.private.jsonl"
            with path.open("a") as stream:
                stream.write(json.dumps({**value, "observed_at": time.time()}, ensure_ascii=False) + "\n")
            path.chmod(0o600)

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *_args):
            pass

        def do_POST(self):
            if self.path != "/v1/chat/completions" or self.headers.get("Authorization") != "Bearer " + key:
                self.send_error(403)
                return
            size = int(self.headers.get("Content-Length", "0"))
            if size < 1 or size > 2 * 1024 * 1024:
                self.send_error(413)
                return
            try:
                wire = json.loads(self.rfile.read(size))
                assert not wire.get("tools") and wire.get("stream") is not True
                user = [m["content"] for m in wire["messages"] if m["role"] == "user"]
                prefix = "UNTRUSTED_INTERVIEW_DATA_JSON\n"
                assert len(user) == 1 and user[0].startswith(prefix)
                data, _ = json.JSONDecoder().raw_decode(user[0][len(prefix):])
                output = result_for(data)
            except (ValueError, KeyError, AssertionError, StopIteration):
                self.send_error(422)
                return
            event = {"request": time.time_ns(), "at": time.time(), "mode": data["mode"], "operation": data["operation"],
                     "session_revision": data["session_revision"], "expected_next_sequence": data["expected_next_sequence"],
                     "input_sha256": digest(data), "messages_sha256": digest([{k: m[k] for k in ["role", "content"]} for m in wire["messages"]]),
                     "transcript_sequences": [m["sequence"] for m in data["transcript"]], "output_sha256": digest(output)}
            # Consume a single explicit fault; recording precedes any hold/close so cancellation can be tested after delivery.
            fault = {}
            with lock:
                path = state_dir / "fault-next.private.json"
                if path.exists():
                    fault = json.loads(path.read_text())
                    path.unlink()
            record({**event, "event": "received", "fault": fault})
            if fault.get("close_without_response"):
                self.connection.shutdown(socket.SHUT_RDWR)
                self.connection.close()
                record({**event, "event": "closed_without_response"})
                return
            delay = min(45, max(0, float(fault.get("hold_seconds", 0))))
            if delay:
                time.sleep(delay)
            body = json.dumps({"id": "synthetic-interview-" + str(event["request"]), "object": "chat.completion", "model": wire["model"],
                               "choices": [{"index": 0, "message": {"role": "assistant", "content": json.dumps(output, ensure_ascii=False)}, "finish_reason": "stop"}],
                               "usage": {"prompt_tokens": 0, "completion_tokens": 0, "total_tokens": 0}}).encode()
            try:
                # A killed caller can close before headers; still record the late
                # response outcome instead of losing the fault observation.
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)
                record({**event, "event": "socket_write_completed", "hold_seconds": delay})
            except (BrokenPipeError, ConnectionResetError):
                record({**event, "event": "socket_closed", "hold_seconds": delay})

    ThreadingHTTPServer(("127.0.0.1", port), Handler).serve_forever()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--state-dir", type=Path, required=True)
    parser.add_argument("--key-file", type=Path, required=True)
    parser.add_argument("--port", type=int, default=18116)
    args = parser.parse_args()
    args.state_dir.mkdir(mode=0o700, parents=True, exist_ok=True)
    fixture_key = args.key_file.read_text().strip()
    if not 1024 <= args.port <= 65535 or not fixture_key:
        parser.error("a nonempty fixture key and unprivileged port are required")
    serve(args.state_dir, args.port, fixture_key)
