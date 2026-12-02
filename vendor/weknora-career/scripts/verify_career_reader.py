#!/usr/bin/env python3
"""Exercise the actual private reader with conspicuously synthetic documents."""
import argparse
import io
import json
import stat
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid
import zipfile
from pathlib import Path

MARKER = "SYNTHETIC CAREER QA ONLY"


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *_args, **_kwargs):
        return None


def synthetic_pdf():
    stream = f"BT /F1 12 Tf 72 750 Td ({MARKER}) Tj 0 -24 Td (Synthetic Python project evidence.) Tj ET".encode()
    objects = [b"<< /Type /Catalog /Pages 2 0 R >>", b"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
               b"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>",
               b"<< /Length " + str(len(stream)).encode() + b" >>\nstream\n" + stream + b"\nendstream",
               b"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"]
    output = bytearray(b"%PDF-1.4\n% synthetic acceptance fixture\n")
    offsets = [0]
    for number, body in enumerate(objects, 1):
        offsets.append(len(output))
        output.extend(f"{number} 0 obj\n".encode() + body + b"\nendobj\n")
    xref = len(output)
    output.extend(f"xref\n0 {len(offsets)}\n0000000000 65535 f \n".encode())
    for offset in offsets[1:]:
        output.extend(f"{offset:010d} 00000 n \n".encode())
    output.extend(f"trailer\n<< /Size {len(offsets)} /Root 1 0 R >>\nstartxref\n{xref}\n%%EOF\n".encode())
    return bytes(output)


def synthetic_docx():
    parts = {
        "[Content_Types].xml": '<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>',
        "_rels/.rels": '<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>',
        "word/document.xml": f'<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>{MARKER}</w:t></w:r></w:p><w:p><w:r><w:t>合成验收简历：Python 示例项目，不代表真实经历。</w:t></w:r></w:p><w:sectPr/></w:body></w:document>',
    }
    output = io.BytesIO()
    with zipfile.ZipFile(output, "w", zipfile.ZIP_STORED) as archive:
        for name, content in parts.items():
            entry = zipfile.ZipInfo(name, date_time=(1980, 1, 1, 0, 0, 0))
            entry.create_system = 3
            entry.external_attr = 0o100600 << 16
            archive.writestr(entry, content)
    return output.getvalue()


def request(opener, origin, token, method, path, body=None, kind=None, timeout=30):
    headers = {"Authorization": "Bearer " + token}
    if body is not None:
        headers.update({"Content-Type": "application/octet-stream", "X-Career-File-Type": kind})
    req = urllib.request.Request(origin + path, data=body, headers=headers, method=method)
    try:
        response = opener.open(req, timeout=timeout)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        raw = response.read((4 << 20) + 1)
        if len(raw) > 4 << 20:
            raise RuntimeError("Reader returned an oversized response")
        return response.status, json.loads(raw)


def verify(origin, token):
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())
    deadline = time.monotonic() + 40
    while True:
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            raise RuntimeError("Authenticated native reader did not become ready")
        try:
            status, health = request(opener, origin, token, "GET", "/health", timeout=min(3, remaining))
            if status == 200 and health == {"service": "career-private-docreader/v2", "ready": True}:
                break
        except (OSError, ValueError):
            pass
        if time.monotonic() >= deadline:
            raise RuntimeError("Authenticated native reader did not become ready")
        time.sleep(0.5)
    status, _ = request(opener, origin, "synthetic-incorrect-service-token", "GET", "/health")
    if status != 401:
        raise RuntimeError("Reader accepted an incorrect infrastructure credential")
    for kind, content in (("pdf", synthetic_pdf()), ("docx", synthetic_docx())):
        status, result = request(opener, origin, token, "POST", "/parse/" + uuid.uuid4().hex, content, kind)
        if status != 200 or MARKER not in result.get("MarkdownContent", ""):
            raise RuntimeError(f"Native synthetic {kind} parsing failed (HTTP {status})")
        blocks = result.get("SourceBlocks", [])
        if not isinstance(blocks, list) or any(block.get("Locator", {}).get("type") != kind for block in blocks):
            raise RuntimeError(f"Native {kind} evidence locators are missing")
        if kind == "pdf" and not blocks:
            raise RuntimeError("Native PDF page locators are missing")
        if result.get("Metadata", {}).get("parser_version") != "career-private-docreader/v2":
            raise RuntimeError("Reader returned an unexpected evidence protocol")
        if kind == "pdf":
            print("Native PDF: real parse and page locators passed; synthetic data only.")
        else:
            # The production Go adapter independently reconstructs Word block
            # positions from the immutable ZIP, never inventing Word pages.
            print("Native DOCX: real text parse passed; Go-side block alignment requires application verification.")
    print("Authenticated protocol readiness and incorrect-credential refusal passed.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--env-file", required=True, type=Path)
    parser.add_argument("--origin", default="http://127.0.0.1:15052")
    parser.add_argument("--write-fixtures", type=Path)
    args = parser.parse_args()
    parsed = urllib.parse.urlsplit(args.origin)
    if parsed.scheme != "http" or parsed.hostname not in ("127.0.0.1", "::1", "localhost") or parsed.username or parsed.path not in ("", "/") or parsed.query or parsed.fragment:
        parser.error("This synthetic development probe accepts literal local origins only")
    if args.env_file.is_symlink() or not args.env_file.is_file() or stat.S_IMODE(args.env_file.stat().st_mode) & 0o077:
        parser.error("Reader credentials must be loaded from a private regular file")
    values = dict(line.split("=", 1) for line in args.env_file.read_text(encoding="utf-8").splitlines() if "=" in line and not line.startswith("#"))
    token = values.get("CAREER_PRIVATE_DOCREADER_TOKEN", "")
    if not 32 <= len(token) <= 512 or any(not 33 <= ord(char) <= 126 for char in token):
        parser.error("A valid private reader credential must be supplied through the private environment file")
    if args.write_fixtures:
        args.write_fixtures.mkdir(parents=True, exist_ok=True)
        for kind, body in (("pdf", synthetic_pdf()), ("docx", synthetic_docx())):
            target = args.write_fixtures / ("synthetic-resume." + kind)
            if target.exists() and target.read_bytes() != body:
                parser.error("Refusing to replace an existing different fixture")
            target.write_bytes(body)
    verify(args.origin.rstrip("/"), token)
