"""Local synthetic model fixture for the isolated OpenViking acceptance server.

Hash-derived vectors exercise real index IO; they have no semantic quality.
Never configure this endpoint as a real user model or send private originals.
"""

import argparse
import base64
import hashlib
import json
import math
import re
import struct
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class SyntheticProvider(BaseHTTPRequestHandler):
    counts = {"chat_requests": 0, "embedding_requests": 0}
    lock = threading.Lock()

    def log_message(self, *_args):
        # Request bodies and authentication headers must never enter fixtures' logs.
        return

    def reply(self, status, data):
        raw = json.dumps(data, ensure_ascii=False).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def do_GET(self):
        if self.path != "/counts":
            self.reply(404, {"error": "not_found"})
            return
        with self.lock:
            counts = dict(self.counts)
        self.reply(200, counts)

    def do_POST(self):
        if self.path not in ("/v1/embeddings", "/v1/chat/completions"):
            self.reply(404, {"error": "not_found"})
            return
        try:
            length = int(self.headers.get("Content-Length", "0"))
            if not 0 < length <= 1024 * 1024:
                raise ValueError("invalid length")
            data = json.loads(self.rfile.read(length))
            if not isinstance(data, dict):
                raise ValueError("invalid JSON shape")
        except (ValueError, UnicodeError):
            self.reply(400, {"error": "invalid_request"})
            return
        if self.path == "/v1/embeddings":
            self.embeddings(data)
        else:
            self.chat(data)

    def embeddings(self, data):
        items = data.get("input")
        items = [items] if isinstance(items, str) else items
        if not isinstance(items, list) or not items or any(not isinstance(x, str) for x in items):
            self.reply(400, {"error": "text_inputs_required"})
            return
        with self.lock:
            self.counts["embedding_requests"] += 1
        results = []
        for index, value in enumerate(items):
            raw = hashlib.sha256(value.encode()).digest()
            vector = [(raw[k] - 127.5) / 128 for k in range(16)]
            norm = math.sqrt(sum(x * x for x in vector))
            vector = [x / norm for x in vector]
            if data.get("encoding_format") == "base64":
                vector = base64.b64encode(struct.pack("<16f", *vector)).decode()
            results.append({"object": "embedding", "index": index, "embedding": vector})
        self.reply(200, {"object": "list", "data": results, "model": "synthetic-career-16",
                         "usage": {"prompt_tokens": 1, "total_tokens": 1}})

    def chat(self, data):
        with self.lock:
            self.counts["chat_requests"] += 1
        canaries = sorted(set(re.findall(r"QAOV-[A-Za-z0-9_-]+", json.dumps(data.get("messages", [])))))
        content = "# Summary\nControlled synthetic protocol test only. " + " ".join(canaries)
        self.reply(200, {"id": "synthetic-openviking", "object": "chat.completion", "created": 1,
                         "model": "synthetic-only", "choices": [{"index": 0,
                         "message": {"role": "assistant", "content": content}, "finish_reason": "stop"}],
                         "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}})


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--port", type=int, default=18106)
    args = parser.parse_args()
    ThreadingHTTPServer(("127.0.0.1", args.port), SyntheticProvider).serve_forever()
