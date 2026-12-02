"""Exercise a disposable Compose installation, including a restart with persisted data."""
import http.cookiejar
import io
import json
from pathlib import Path
import secrets
import subprocess
import sys
import urllib.request
import zipfile

ROOT = Path(__file__).resolve().parents[2]
PORT = next(line.split("=", 1)[1] for line in (ROOT / ".runtime/local/stack.env").read_text().splitlines()
            if line.startswith("NC_LOCAL_PORT="))
BASE = "http://127.0.0.1:" + PORT
client = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
scope = ""


def api(path, data=None, content_type="application/json", method=None):
    headers = {"Origin": BASE}
    if scope:
        headers["X-User-Scope"] = scope
    if data is not None:
        headers["Content-Type"] = content_type
        if not isinstance(data, bytes):
            data = json.dumps(data).encode()
    req = urllib.request.Request(BASE + path, data=data, headers=headers, method=method)
    with client.open(req, timeout=100) as res:
        return json.load(res) if res.status != 204 else None


def sample_docx():
    # A small valid OOXML document assembled only from synthetic text.
    file = io.BytesIO()
    with zipfile.ZipFile(file, "w", zipfile.ZIP_DEFLATED) as archive:
        archive.writestr("[Content_Types].xml", '<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>')
        archive.writestr("_rels/.rels", '<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>')
        archive.writestr("word/document.xml", '<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>合成简历。负责 quickstart 数据检索与质量评估。使用结构化数据验证搜索范围和交付结果。</w:t></w:r></w:p></w:body></w:document>')
    return file.getvalue()


def upload():
    boundary = "NextChapter" + secrets.token_hex(12)
    start = (f'--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="sample.docx"\r\n'
             'Content-Type: application/vnd.openxmlformats-officedocument.wordprocessingml.document\r\n\r\n').encode()
    return api("/api/documents", start + sample_docx() + f"\r\n--{boundary}--\r\n".encode(),
               "multipart/form-data; boundary=" + boundary)


if __name__ == "__main__":
    credentials = {"email": "clone-" + secrets.token_hex(8) + "@example.test", "password": "Test" + secrets.token_hex(12)}
    user = api("/api/auth/register", {**credentials, "name": "开源验收"})["user"]
    scope = f"{user['tenantId']}:{user['id']}"
    job = api("/api/jobs", {"title": "验收岗位", "company": "示例企业", "text": "负责 quickstart 关键词检索、数据质量分析以及交付验证。"})
    resume = upload()
    for doc in [job, resume]:
        assert doc["status"] == "ready", (doc["kind"], doc["status"])
        assert api("/api/rag/search", {"query": "quickstart", "documentIds": [doc["id"]]})["hits"]
    subprocess.run([sys.executable, "scripts/local.py", "stop"], cwd=ROOT, check=True)
    subprocess.run([sys.executable, "scripts/local.py", "up"], cwd=ROOT, check=True)
    assert api("/api/auth/login", credentials)["user"]["id"] == user["id"]
    for doc in [job, resume]:
        path = "/api/documents/" + doc["id"]
        assert "quickstart" in api(path + "/text?kind=" + doc["kind"])["text"]
        api(path + "?kind=" + doc["kind"], method="DELETE")
    assert api("/api/settings")["usage"]["requests"] == 0
    print("PASS: registration, login, DOCX parsing, job storage, private search and persistence across restart")
