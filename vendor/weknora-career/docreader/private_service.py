"""Opt-in private Career transport over the existing native Parser.

This is not the general native /read endpoint. Only authenticated byte-only
PDF/DOCX requests are accepted. Optional PDF OCR uses only bundled CPU weights.
No storage, index, URL, cloud override or LLM pipeline is exposed. Loopback
HTTP is default; non-loopback binds require
TLS. Use OS/container egress denial and private encrypted/tmpfs storage in
production: Python connection guards are defense in depth, not an OS sandbox.
"""
import argparse
import contextlib
import hashlib
import hmac
import io
import ipaddress
import json
import logging
import os
from pathlib import Path
import re
import shutil
import signal
import socket
import ssl
import subprocess
import sys
import tempfile
import threading
import time
import urllib.parse
import xml.parsers.expat
import zipfile
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT))
MAX_FILE = 10 << 20
MAX_RESPONSE = 4 << 20
MAX_TEXT = 1 << 20
WORKER_SECONDS = 25
# Cold imports and model verification can wait on disk during a fresh install.
# This wall-clock allowance is only for the internal, empty startup probe.
STARTUP_SECONDS = 90
SERVICE = "career-private-docreader/v2"
OCR_SERVICE = "career-private-docreader/v3"


class Rejected(Exception):
    def __init__(self, code):
        self.code = code


def unsafe_path(text):
    return any(ord(c) < 32 or ord(c) == 127 for c in text) or any(c in text for c in "\\:%")


# OOXML varies the first 32 bytes per file. Only the exact remaining
# bytes of either bundled Noto SC font qualify for a larger entry.
EXPORT_FONT_DIGESTS = {
    10595876: "fa8649ec30ba96c884a34172ec0625060c763253a74d90620e1f1c6ede55e28b",
    14854656: "c57e2262920a9fa1411f683a661d1a6a7ea6849548b01672d2f93de69ace9daa",
}


def validate_export_font(archive, entry):
    expected = EXPORT_FONT_DIGESTS.get(entry.file_size)
    if entry.filename != "word/fonts/font1.odttf" or not expected:
        raise Rejected("resource_limit")
    with archive.open(entry) as source:
        if len(source.read(32)) != 32:
            raise Rejected("invalid_file")
        digest = hashlib.sha256()
        remaining = entry.file_size - 32
        while remaining:
            chunk = source.read(min(remaining, 64 * 1024))
            if not chunk:
                raise Rejected("invalid_file")
            digest.update(chunk)
            remaining -= len(chunk)
        if source.read(1) or digest.hexdigest() != expected:
            raise Rejected("resource_limit")


def validate(content, kind):
    if not content or len(content) > MAX_FILE:
        raise Rejected("resource_limit" if len(content) > MAX_FILE else "invalid_file")
    if kind == "pdf":
        if not content.startswith(b"%PDF-"):
            raise Rejected("invalid_file")
        from pypdf import PdfReader
        try:
            pdf = PdfReader(io.BytesIO(content), strict=True)
            if pdf.is_encrypted:
                raise Rejected("invalid_file")
            if not 1 <= len(pdf.pages) <= 100:
                raise Rejected("resource_limit")
        except Rejected:
            raise
        except Exception:
            raise Rejected("invalid_file") from None
        return
    if kind != "docx":
        raise Rejected("invalid_file")
    try:
        archive = zipfile.ZipFile(io.BytesIO(content))
        names = set()
        text_only = True
        total = 0
        if len(archive.infolist()) > 1024:
            raise Rejected("resource_limit")
        for entry in archive.infolist():
            name = entry.filename
            import posixpath
            if not name or unsafe_path(name) or name.startswith("/") or posixpath.normpath(name) != name.rstrip("/") or name.startswith("../") or name in names or entry.flag_bits & 1:
                raise Rejected("invalid_file")
            mode = (entry.external_attr >> 16) & 0o170000
            if mode not in (0, 0o100000, 0o040000):
                raise Rejected("invalid_file")
            names.add(name)
            if name.lower().startswith(("word/media/", "word/header", "word/footer", "word/footnotes",
                                        "word/endnotes", "word/comments", "word/charts/")):
                text_only = False
            total += entry.file_size
            if total > 32 << 20:
                raise Rejected("resource_limit")
            if entry.file_size > 8 << 20:
                validate_export_font(archive, entry)
                continue
            if "vbaproject" in name.lower() or name.lower().startswith("word/embeddings/"):
                raise Rejected("invalid_file")
            with archive.open(entry) as source:
                data = source.read((8 << 20) + 1)
            if len(data) > 8 << 20:
                raise Rejected("resource_limit")
            if name.lower().endswith((".xml", ".rels")):
                parser = xml.parsers.expat.ParserCreate()
                depth = nodes = 0
                def reject(*_args):
                    raise Rejected("invalid_file")
                def start(element, attrs):
                    nonlocal depth, nodes, text_only
                    if name == "word/document.xml" and element.split(":")[-1] in (
                            "drawing", "pict", "object", "oMath", "altChunk", "hyperlink", "fldSimple",
                            "instrText", "sdt", "del", "ins", "vMerge", "gridSpan"):
                        text_only = False
                    depth += 1
                    nodes += 1
                    if depth > 128 or nodes > 100000:
                        raise Rejected("resource_limit")
                    if name.lower().endswith(".rels") and element.split(":")[-1] == "Relationship":
                        target, mode = attrs.get("Target", ""), attrs.get("TargetMode", "")
                        relation = attrs.get("Type", "")
                        if not target or len(target) > 2048 or "\\" in target or any(ord(c) < 32 or ord(c) == 127 for c in target):
                            reject()
                        u = urllib.parse.urlsplit(target)
                        if mode.lower() == "external":
                            allowed = {"http://schemas.openxmlformats.org/officeDocument/2006/relationships/hyperlink", "http://purl.oclc.org/ooxml/officeDocument/relationships/hyperlink"}
                            if relation not in allowed or u.scheme not in ("https", "http", "mailto") or (u.scheme in ("https", "http") and (not u.netloc or u.username is not None)):
                                reject()
                        else:
                            if mode not in ("", "Internal") or u.scheme or u.netloc or u.query or not u.path or u.path.startswith("/") or unsafe_path(target):
                                reject()
                            base = "" if name == "_rels/.rels" else posixpath.dirname(posixpath.dirname(name))
                            if name != "_rels/.rels" and posixpath.basename(posixpath.dirname(name)) != "_rels":
                                reject()
                            resolved = posixpath.normpath(posixpath.join(base, u.path))
                            if resolved in (".", "..") or resolved.startswith("../"):
                                reject()
                def end(_element):
                    nonlocal depth
                    depth -= 1
                parser.StartElementHandler = start
                parser.EndElementHandler = end
                parser.StartDoctypeDeclHandler = reject
                parser.ExternalEntityRefHandler = reject
                parser.Parse(data, True)
        if not {"[Content_Types].xml", "_rels/.rels", "word/document.xml"}.issubset(names):
            raise Rejected("invalid_file")
        return text_only
    except Rejected:
        raise
    except Exception:
        raise Rejected("invalid_file") from None


def worker_limits():
    import resource
    resource.setrlimit(resource.RLIMIT_CORE, (0, 0))
    resource.setrlimit(resource.RLIMIT_FSIZE, (MAX_RESPONSE, MAX_RESPONSE))
    resource.setrlimit(resource.RLIMIT_CPU, (WORKER_SECONDS, WORKER_SECONDS + 1))
    # Darwin does not enforce Linux's address-space limit and can reject it
    # before even the parser health check. Production Linux keeps the cap;
    # local macOS still has CPU, wall-clock, input/output and process limits.
    if sys.platform.startswith("linux"):
        resource.setrlimit(resource.RLIMIT_AS, (2 << 30, 2 << 30))


def docx_text(content):
    """Use the same DOCX and Markdown libraries without importing unrelated converters."""
    import mammoth
    from markdownify import markdownify

    try:
        result = mammoth.convert_to_html(io.BytesIO(content), external_file_access=False)
        if result.messages or "<img" in result.value:
            return None
        return markdownify(result.value, heading_style="ATX", table_infer_header=True, bullets="-").strip() or None
    except (MemoryError, Rejected):
        raise
    except Exception:
        # Keep the native fallback for files outside the lightweight path.
        return None


def worker(kind, local_pdf_ocr=False):
    # Child-only restrictions. No API key, proxy, cloud config or original
    # filename is inherited. stdout is one bounded result; stderr is discarded.
    worker_limits()
    logging.disable(logging.CRITICAL)
    attempted = []
    def no_network(*_args, **_kwargs):
        attempted.append(True)
        raise Rejected("parser_failed")
    socket.socket.connect = no_network
    socket.create_connection = no_network
    try:
        import requests
        requests.sessions.Session.request = no_network
        if kind == "health":
            from docreader.parser import Parser
            # Check the DOCX converter once even though PDF workers skip it.
            from markitdown import MarkItDown
            if local_pdf_ocr:
                from docreader.private_ocr import model_params
                model_params()
            return {"ready": callable(Parser) and callable(MarkItDown) and not attempted}
        content = sys.stdin.buffer.read(MAX_FILE + 1)
        text_only = validate(content, kind)
        converted = docx_text(content) if kind == "docx" and text_only else None
        if converted is not None:
            from types import SimpleNamespace
            result = SimpleNamespace(content=converted, metadata={}, source_blocks=[], images={})
        elif local_pdf_ocr and kind == "pdf":
            from docreader.parser import PDFParser
            from docreader.private_ocr import TooManyScans, UnreadableScan, needs_font_ocr, transcribe_pages
            try:
                result = PDFParser(file_name="source.pdf").parse_with_scanned_text(
                    content, transcribe_pages, needs_font_ocr=needs_font_ocr
                )
            except TooManyScans:
                raise Rejected("resource_limit") from None
            except UnreadableScan:
                raise Rejected("ocr_unreadable") from None
        else:
            from docreader.parser import Parser
            result = Parser().parse_file("source." + kind, kind, content, parser_engine="builtin")
        if attempted:
            raise Rejected("parser_failed")
        if len(result.content.encode("utf-8")) > MAX_TEXT or len(result.source_blocks) > 10000:
            raise Rejected("resource_limit")
        scanned_count = int(result.metadata.get("scanned_page_count", 0))
        has_scans = scanned_count > 0 or result.metadata.get("image_source_type") == "scanned_pdf"
        if has_scans and (not local_pdf_ocr or kind != "pdf" or scanned_count < 1):
            raise Rejected("needs_ocr")
        if not result.content.strip():
            raise Rejected("empty_document")
        # Strip all asset payloads, storage paths and unapproved diagnostics.
        # Source markdown remains untrusted text; callers must not render/fetch it.
        metadata = {"coverage": "text_only", "parser": "native_docreader",
                    "parser_version": OCR_SERVICE if local_pdf_ocr else SERVICE}
        if has_scans:
            metadata.update(coverage="text_with_local_ocr", ocr_page_count=str(scanned_count))
        for key in ("page_count", "scanned_page_count"):
            if key in result.metadata:
                metadata[key] = str(int(result.metadata[key]))
        blocks = []
        for block in result.source_blocks:
            position = block["locator"]
            # Positions only: omit unbounded quotes, titles, arbitrary IDs and
            # diagnostic metadata. Go independently validates/re-aligns these.
            locator = {"type": position.get("type", "")}
            # Retain only the conservative boolean limitation, never a parser
            # assertion that a mapping is verified or a source quote is true.
            if "partial" in position and type(position["partial"]) is not bool:
                raise Rejected("parser_failed")
            if position.get("partial") is True:
                locator["partial"] = True
            for field in ("page", "block"):
                if field in position:
                    value = int(position[field])
                    if not 1 <= value <= 10000:
                        raise Rejected("parser_failed")
                    locator[field] = value
            if "bbox" in position:
                box = position["bbox"]
                if len(box) != 4 or any(not 0 <= float(v) <= 1 for v in box):
                    raise Rejected("parser_failed")
                locator["bbox"] = box
            start, end = int(block["start"]), int(block["end"])
            if not 0 <= start < end <= len(result.content):
                raise Rejected("parser_failed")
            blocks.append({"Start": start, "End": end, "Locator": locator})
        return {"MarkdownContent": result.content, "Metadata": metadata,
                "SourceBlocks": blocks,
                "ImageRefs": [{"Filename": "omitted-image"}] if result.images else []}
    except Rejected as error:
        return {"code": error.code}
    except Exception:
        return {"code": "parser_failed"}


def kill(process):
    if process is not None:
        with contextlib.suppress(ProcessLookupError):
            os.killpg(process.pid, signal.SIGKILL)
        with contextlib.suppress(subprocess.TimeoutExpired):
            process.wait(timeout=2)


class State:
    def __init__(self, token, temp_root, local_pdf_ocr=False):
        self.token, self.temp_root = token, temp_root
        self.local_pdf_ocr = local_pdf_ocr
        self.service = OCR_SERVICE if local_pdf_ocr else SERVICE
        self.lock = threading.Lock()
        self.runs, self.cancelled = {}, {}
        # OCR sessions retain their working set across pages. Serialize jobs in
        # OCR mode so two simultaneous scans do not exhaust the reader budget.
        self.slots = threading.BoundedSemaphore(1 if local_pdf_ocr else 2)
        self.ready = False

    def cancel(self, request_id):
        with self.lock:
            now = time.monotonic()
            self.cancelled = {k: v for k, v in self.cancelled.items() if v > now}
            if len(self.cancelled) >= 4096:
                return False
            self.cancelled[request_id] = now + 60
            process = self.runs.get(request_id)
        kill(process)
        return True

    def run(self, request_id, kind, data, already_acquired=False):
        if not already_acquired and not self.slots.acquire(blocking=False):
            return {"code": "busy"}
        process = None
        output_file = None
        try:
            with tempfile.TemporaryDirectory(prefix="request-", dir=self.temp_root) as directory:
                os.chmod(directory, 0o700)
                env = {"PATH": os.environ.get("PATH", ""), "HOME": directory, "TMPDIR": directory,
                       "TMP": directory, "TEMP": directory, "OPENBLAS_NUM_THREADS": "1", "OMP_NUM_THREADS": "1",
                       "PYTHONNOUSERSITE": "1", "PYTHONDONTWRITEBYTECODE": "1"}
                with self.lock:
                    if self.cancelled.get(request_id, 0) > time.monotonic() or request_id in self.runs:
                        return {"code": "cancelled"}
                    output_file = tempfile.TemporaryFile(mode="w+b", dir=directory)
                    command = [sys.executable, "-I", str(Path(__file__).resolve()), "--worker", kind]
                    if self.local_pdf_ocr:
                        command.append("--local-pdf-ocr")
                    process = subprocess.Popen(command,
                                               stdin=subprocess.PIPE, stdout=output_file, stderr=subprocess.DEVNULL,
                                               env=env, cwd=directory, start_new_session=True)
                    self.runs[request_id] = process
                try:
                    process.communicate(data, timeout=STARTUP_SECONDS if kind == "health" else WORKER_SECONDS)
                except subprocess.TimeoutExpired:
                    kill(process)
                    return {"code": "timeout"}
                with self.lock:
                    if self.cancelled.get(request_id, 0) > time.monotonic():
                        return {"code": "cancelled"}
                output_file.seek(0)
                output = output_file.read(MAX_RESPONSE + 1)
                if len(output) >= MAX_RESPONSE:
                    return {"code": "resource_limit"}
                if process.returncode == -signal.SIGXCPU:
                    return {"code": "timeout"}
                if process.returncode != 0:
                    return {"code": "parser_failed"}
                return json.loads(output)
        except Exception:
            return {"code": "parser_failed"}
        finally:
            kill(process)
            if process is not None and process.stdin is not None:
                process.stdin.close()
            if output_file is not None:
                output_file.close()
            with self.lock:
                if process is not None and self.runs.get(request_id) is process:
                    self.runs.pop(request_id, None)
            if not already_acquired:
                self.slots.release()


class PrivateServer(ThreadingHTTPServer):
    # Bound total accepted threads as well as the two body/parse slots.
    daemon_threads = True
    def __init__(self, *args, **kwargs):
        self.connections = threading.BoundedSemaphore(32)
        self.tls_context = None
        super().__init__(*args, **kwargs)
    def get_request(self):
        connection, address = self.socket.accept()
        connection.settimeout(3)
        if self.tls_context is not None:
            try:
                # Handshake happens in the bounded handler thread, never the
                # accepting thread. A silent TLS peer cannot block accept().
                connection = self.tls_context.wrap_socket(connection, server_side=True, do_handshake_on_connect=False)
            except Exception:
                connection.close()
                raise
        return connection, address
    def process_request(self, request, client_address):
        if not self.connections.acquire(blocking=False):
            self.shutdown_request(request)
            return
        try:
            super().process_request(request, client_address)
        except Exception:
            self.connections.release()
            raise
    def process_request_thread(self, request, client_address):
        try:
            super().process_request_thread(request, client_address)
        finally:
            self.connections.release()
    def handle_error(self, request, client_address):
        pass  # Do not print parser/request exception traces.


class Handler(BaseHTTPRequestHandler):
    server_version = "PrivateDocReader"
    sys_version = ""
    def log_message(self, *_args):
        pass  # Never log paths, headers, plaintext, or native exception strings.
    def setup(self):
        super().setup()
        self.connection.settimeout(3 if isinstance(self.connection, ssl.SSLSocket) else 5)
    def reply(self, status, body):
        data = json.dumps(body, ensure_ascii=False).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Cache-Control", "no-store, private")
        self.send_header("X-Content-Type-Options", "nosniff")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        with contextlib.suppress(BrokenPipeError, ConnectionResetError):
            self.wfile.write(data)
    def authorized(self):
        values = self.headers.get_all("Authorization", [])
        return len(values) == 1 and hmac.compare_digest(values[0].encode("utf-8"), ("Bearer " + self.server.state.token).encode("ascii"))
    def do_GET(self):
        if not self.authorized():
            return self.reply(401, {"code": "unavailable"})
        if self.path != "/health":
            return self.reply(404, {"code": "unavailable"})
        state = self.server.state
        return self.reply(200 if state.ready else 503, {"service": state.service, "ready": state.ready})
    def do_DELETE(self):
        if not self.authorized():
            return self.reply(401, {"code": "unavailable"})
        if not re.fullmatch(r"/parse/[a-f0-9]{32}", self.path):
            return self.reply(404, {"code": "invalid_file"})
        accepted = self.server.state.cancel(self.path.rsplit("/", 1)[1])
        return self.reply(200 if accepted else 503, {"code": "cancelled" if accepted else "busy"})
    def do_POST(self):
        if not self.authorized():
            return self.reply(401, {"code": "unavailable"})
        if not re.fullmatch(r"/parse/[a-f0-9]{32}", self.path):
            return self.reply(404, {"code": "invalid_file"})
        if not self.server.state.ready:
            return self.reply(503, {"code": "unavailable"})
        lengths = self.headers.get_all("Content-Length", [])
        kinds = self.headers.get_all("X-Career-File-Type", [])
        if self.headers.get("Transfer-Encoding") or len(lengths) != 1 or not lengths[0].isdigit() or len(kinds) != 1 or kinds[0] not in ("pdf", "docx") or self.headers.get("Content-Type") != "application/octet-stream":
            return self.reply(400, {"code": "invalid_file"})
        length = int(lengths[0])
        if length < 1 or length > MAX_FILE:
            return self.reply(413, {"code": "resource_limit"})
        if not self.server.state.slots.acquire(blocking=False):
            return self.reply(503, {"code": "busy"})
        try:
            try:
                data = self.rfile.read(length)
            except (TimeoutError, OSError):
                return self.reply(400, {"code": "invalid_file"})
            if len(data) != length:
                return self.reply(400, {"code": "invalid_file"})
            result = self.server.state.run(self.path.rsplit("/", 1)[1], kinds[0], data, already_acquired=True)
        finally:
            self.server.state.slots.release()
        code = result.get("code")
        status = 200 if not code else {"busy": 503, "unavailable": 503, "timeout": 504, "cancelled": 409, "resource_limit": 413}.get(code, 422)
        return self.reply(status, result)


def main():
    args = argparse.ArgumentParser()
    args.add_argument("--worker", choices=("health", "pdf", "docx"))
    args.add_argument("--local-pdf-ocr", action="store_true")
    args.add_argument("--host", default="127.0.0.1")
    args.add_argument("--port", type=int, default=50052)
    options = args.parse_args()
    if options.worker:
        result = worker(options.worker, options.local_pdf_ocr)
        encoded = json.dumps(result, ensure_ascii=False).encode("utf-8")
        sys.stdout.buffer.write(encoded if len(encoded) <= MAX_RESPONSE else b'{"code":"resource_limit"}')
        return
    token = os.environ.get("CAREER_PRIVATE_DOCREADER_TOKEN", "")
    if not 32 <= len(token) <= 512 or any(not 33 <= ord(c) <= 126 for c in token):
        raise SystemExit("private docreader configuration is invalid")
    try:
        local = ipaddress.ip_address(options.host).is_loopback
    except ValueError:
        local = False
    cert, key = os.environ.get("CAREER_PRIVATE_DOCREADER_TLS_CERT"), os.environ.get("CAREER_PRIVATE_DOCREADER_TLS_KEY")
    if (not local and not (cert and key)) or bool(cert) != bool(key):
        raise SystemExit("private docreader TLS configuration is invalid")
    ocr_mode = os.environ.get("CAREER_PRIVATE_DOCREADER_OCR") or "false"
    if ocr_mode not in ("true", "false") or options.local_pdf_ocr:
        raise SystemExit("private docreader OCR configuration is invalid")
    import resource
    resource.setrlimit(resource.RLIMIT_CORE, (0, 0))
    logging.disable(logging.CRITICAL)
    with tempfile.TemporaryDirectory(prefix="weknora-career-private-") as directory:
        os.chmod(directory, 0o700)
        state = State(token, directory, local_pdf_ocr=ocr_mode == "true")
        probe = state.run("health", "health", b"")
        if probe.get("code") == "timeout":
            raise SystemExit("private native parser startup check timed out")
        state.ready = probe.get("ready") is True
        if not state.ready:
            raise SystemExit("private native parser dependencies are unavailable")
        server = PrivateServer((options.host, options.port), Handler)
        server.daemon_threads = True
        server.state = state
        if cert:
            tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
            tls.minimum_version = ssl.TLSVersion.TLSv1_2
            try:
                tls.load_cert_chain(cert, key)
            except (OSError, ssl.SSLError):
                raise SystemExit("private docreader TLS configuration is invalid") from None
            server.tls_context = tls
        def stop(*_args):
            raise KeyboardInterrupt()
        signal.signal(signal.SIGTERM, stop)
        print("CAREER_PRIVATE_READY", server.server_address[1], flush=True)
        try:
            server.serve_forever()
        except KeyboardInterrupt:
            pass
        finally:
            server.server_close()
            with state.lock:
                processes = list(state.runs.values())
            for process in processes:
                kill(process)
            shutil.rmtree(directory, ignore_errors=True)


if __name__ == "__main__":
    main()
