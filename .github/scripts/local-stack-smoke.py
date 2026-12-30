"""Exercise a disposable Compose installation with synthetic data and no model key."""
import hashlib
import http.cookiejar
import io
import json
from pathlib import Path
import secrets
import subprocess
import sys
import urllib.error
import urllib.request
import uuid
import zipfile
from xml.sax.saxutils import escape

ROOT = Path(__file__).resolve().parents[2]
PORT = next(line.split("=", 1)[1] for line in (ROOT / ".runtime/local/stack.env").read_text().splitlines()
            if line.startswith("NC_LOCAL_PORT="))
BASE = "http://127.0.0.1:" + PORT


class Session:
    def __init__(self):
        self.client = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
        self.scope = ""

    def request(self, path, data=None, content_type="application/json", method=None, binary=False, expected=200):
        headers = {"Origin": BASE}
        if self.scope:
            headers["X-User-Scope"] = self.scope
        if data is not None:
            headers["Content-Type"] = content_type
            if not isinstance(data, bytes):
                data = json.dumps(data).encode()
        req = urllib.request.Request(BASE + path, data=data, headers=headers, method=method)
        try:
            response = self.client.open(req, timeout=100)
        except urllib.error.HTTPError as error:
            response = error
        with response as res:
            assert res.status == expected, (method or ("POST" if data is not None else "GET"), path, res.status, expected)
            if expected >= 400:
                return json.load(res)
            if expected == 204:
                return None
            if binary:
                assert "attachment" in res.headers.get("Content-Disposition", ""), path
                return res.read()
            return json.load(res)

    def register(self):
        credentials = {"email": "clone-" + secrets.token_hex(8) + "@example.test", "password": "Test" + secrets.token_hex(12)}
        user = self.request("/api/auth/register", {**credentials, "name": "开源验收" + secrets.token_hex(4)})["user"]
        self.scope = f"{user['tenantId']}:{user['id']}"
        return credentials, user


def check_public_assets():
    client = Session().client
    with client.open(BASE + "/materials", timeout=10) as res:
        assert res.status == 200 and res.headers.get_content_type() == "text/html"
        assert "no-store" in res.headers.get("Cache-Control", "")
        assert "frame-ancestors 'self'" in res.headers.get("Content-Security-Policy", "")
    missing = Session().request("/assets/unavailable-chunk.js", expected=404)
    assert missing["error"]["code"] == "not_found"
    for path in ("/notice-worker.js", "/offline/index.html", "/offline/worker.js", "/offline/editor.js", "/offline/vault.js"):
        with client.open(BASE + path, timeout=10) as res:
            assert res.status == 200, path
            types = ("text/html",) if path.endswith(".html") else ("text/javascript", "application/javascript")
            assert res.headers.get_content_type() in types, path
            assert "no-store" in res.headers.get("Cache-Control", ""), path
            assert res.read() == (ROOT / "web/public" / path.lstrip("/")).read_bytes(), path


def check_calendar(session):
    subscription = "/api/calendar/subscription"
    path = session.request(subscription, method="POST")["path"]
    assert path.startswith("/api/calendar/feed/") and path.endswith(".ics")
    with Session().client.open(BASE + path, timeout=10) as res:
        assert res.status == 200 and res.headers.get_content_type() == "text/calendar"
        assert res.read().startswith(b"BEGIN:VCALENDAR")
    session.request(subscription, method="DELETE", expected=204)


def sample_docx(text):
    # A valid OOXML original assembled only from synthetic text; no fixture downloads.
    file = io.BytesIO()
    with zipfile.ZipFile(file, "w", zipfile.ZIP_DEFLATED) as archive:
        archive.writestr("[Content_Types].xml", '<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>')
        archive.writestr("_rels/.rels", '<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>')
        archive.writestr("word/document.xml", '<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>' + escape(text) + '</w:t></w:r></w:p></w:body></w:document>')
    return file.getvalue()


def upload(session, original):
    boundary = "NextChapter" + secrets.token_hex(12)
    start = (f'--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="sample.docx"\r\n'
             'Content-Type: application/vnd.openxmlformats-officedocument.wordprocessingml.document\r\n\r\n').encode()
    return session.request("/api/documents", start + original + f"\r\n--{boundary}--\r\n".encode(),
                           "multipart/form-data; boundary=" + boundary)


def document_path(document):
    return "/api/documents/" + document["id"]


def assert_private_lists(session, documents, draft_id):
    for kind in ["resume", "job"]:
        own = session.request("/api/documents?kind=" + kind)["documents"]
        assert {doc["id"] for doc in own} == {doc["id"] for doc in documents if doc["kind"] == kind}, kind
    assert [draft["id"] for draft in session.request("/api/template-drafts")["drafts"]] == [draft_id]


def check_word_roundtrip():
    session = Session()
    session.register()
    for template in ("plain-paper", "terracotta-editorial"):
        marker = "wordroundtrip" + secrets.token_hex(4)
        original = session.request("/api/resume/export", {
            "title": "导出回传验收", "templateId": template, "format": "docx",
            "content": "软件测试工程师\n\n## 工作经历\n\n三年软件测试经验，核对原文 " + marker,
        }, binary=True)
        doc = upload(session, original)
        assert doc["status"] == "ready", template
        path = document_path(doc)
        versions = session.request(path + "/versions?kind=resume")["versions"]
        assert len(versions) == 1
        version = path + "/versions/" + versions[0]["id"]
        assert marker in session.request(version + "/text?kind=resume")["text"]
        assert session.request(version + "/download?kind=resume", binary=True) == original
        assert session.request("/api/rag/search", {"query": marker, "mode": "keyword", "documentIds": [doc["id"]]})["hits"]
    print("PASS: exported sans and serif DOCX re-upload, text, search and original bytes", flush=True)


def run():
    check_public_assets()
    check_word_roundtrip()
    session = Session()
    credentials, user = session.register()
    check_calendar(session)
    print("PASS: push worker, offline editor assets and public calendar feed", flush=True)
    anon = Session()
    assert anon.request("/api/auth/login", {**credentials, "password": "incorrect123"}, expected=401)["error"]["code"] == "login_failed"
    assert anon.request("/api/auth/register", {**credentials, "email": secrets.token_hex(8) + "@example.test", "name": user["name"]}, expected=409)["error"]["code"] == "username_taken"
    assert anon.request("/api/auth/register", {**credentials, "name": "昵称" + secrets.token_hex(5)}, expected=409)["error"]["code"] == "email_registered"
    original = sample_docx("合成简历。负责 quickstart 数据检索与质量评估。原始版本标记 oldversion。")
    job = session.request("/api/jobs", {"title": "验收岗位", "company": "示例企业", "text": "负责 Kubernetes 和 quickstart 关键词检索、数据质量分析以及交付验证。原始岗位 oldversion。"})
    for mode in ("vector", "hybrid"):
        result = session.request("/api/rag/search", {"query": "K8s", "mode": mode, "documentIds": [job["id"]]})
        assert result["mode"] == mode and any("Kubernetes" in hit["text"] for hit in result["hits"]), mode
    resume = upload(session, original)
    frozen = []
    for doc in [job, resume]:
        path, kind = document_path(doc), doc["kind"]
        assert doc["status"] == "ready", (kind, doc["status"])
        assert session.request("/api/rag/search", {"query": "quickstart", "mode": "keyword", "documentIds": [doc["id"]]})["hits"], kind
        versions = session.request(path + "/versions?kind=" + kind)["versions"]
        assert len(versions) == 1 and versions[0]["isCurrent"], kind
        first = versions[0]
        old_text = session.request(path + "/versions/" + first["id"] + "/text?kind=" + kind)["text"]
        digest = hashlib.sha256(old_text.encode()).hexdigest()
        text_path = path + "/versions/" + first["id"] + "/text?kind=" + kind + "&sha256=" + digest
        assert session.request(text_path)["text"] == old_text
        session.request(text_path.rsplit("=", 1)[0] + "=" + "0" * 64, expected=409)
        file_path = path + "/versions/" + first["id"] + "/download?kind=" + kind
        downloaded = session.request(file_path, binary=True)
        assert hashlib.sha256(downloaded).hexdigest() == first["sha256"], kind
        if kind == "resume":
            assert downloaded == original, "uploaded DOCX original changed"
        corrected_text = "合成资料新版本。quickstart currentversion，仅用于冷启动验收。"
        correction = {"title": doc["title"], "text": corrected_text, "expectedRevision": doc["revision"],
                      "requestKey": str(uuid.uuid4()), "confirmIndex": True}
        current = session.request(path + "/text-versions?kind=" + kind, correction)
        assert current["revision"] > doc["revision"] and current["versionId"] != first["id"], kind
        assert current["status"] == "ready", (kind, current["status"])
        assert "currentversion" in session.request(path + "/text?kind=" + kind)["text"], kind
        assert session.request(text_path)["text"] == old_text, "historical text followed current version"
        assert session.request(file_path, binary=True) == downloaded, "historical original changed"
        versions = session.request(path + "/versions?kind=" + kind)["versions"]
        assert len(versions) == 2 and sum(version["isCurrent"] for version in versions) == 1, kind
        frozen.append((current, text_path, old_text, file_path, downloaded))
    documents = [item[0] for item in frozen]
    print("PASS: registration, DOCX parsing, job storage, scoped search, versions, frozen text and exact originals", flush=True)

    draft_id = str(uuid.uuid4())
    draft_path = "/api/template-drafts/" + draft_id
    draft_body = {"title": "合成模板草稿", "templateId": "plain-paper", "content": "# 合成候选人\n\n只用于私有草稿持久化验收。",
                  "expectedRevision": 0, "resumeId": None, "approvedId": None}
    draft = session.request(draft_path, draft_body, method="PUT")
    assert draft["revision"] == 1 and draft["content"] == draft_body["content"]
    assert session.request(draft_path, draft_body, method="PUT")["revision"] == 1, "identical retry duplicated draft revision"
    assert_private_lists(session, documents, draft_id)
    stranger = Session()
    stranger.register()
    assert stranger.request("/api/template-drafts")["drafts"] == []
    for doc in documents:
        path, kind = document_path(doc), doc["kind"]
        assert stranger.request("/api/documents?kind=" + kind)["documents"] == []
        stranger.request(path + "/text?kind=" + kind, expected=404)
        stranger.request(path + "/versions?kind=" + kind, expected=404)
    stranger.request(draft_path, expected=404)
    stranger.request(draft_path, {"expectedRevision": 1}, method="DELETE", expected=409)
    assert session.request(draft_path)["content"] == draft_body["content"]
    experience_path = "/api/experiences/" + str(uuid.uuid4())
    entry = {"title": "合成经历", "skills": "SQL", "outcome": "减少等待", "background": "检索", "challenge": "延迟", "responsibility": "测试", "action": "记录耗时", "revision": 0}
    assert session.request(experience_path, entry, method="PUT")["revision"] == 1
    session.request(experience_path, entry, method="PUT", expected=409)
    assert not stranger.request("/api/experiences")["items"]
    current_job = next(doc for doc in documents if doc["kind"] == "job")
    job_path = document_path(current_job)
    for archived in [True, False]:
        session.request(job_path + "/archive?kind=job", {"archived": archived}, method="PUT", expected=204)
        assert bool(session.request("/api/documents?kind=job&archived=1")["documents"]) is archived
    job_preview = session.request(job_path + "/impact?kind=job")
    record = session.request("/api/applications", {
        "company": "示例企业", "role": "验收岗位", "status": "applied", "nextAt": "2020-12-02T00:00:00Z",
        "tracking": {"jdDocumentId": current_job["id"], "progress": "applied", "appliedAt": "2026-12-01T06:00:00Z"},
        "submission": {"jobVersionId": current_job["versionId"], "source": {"kind": "draft", "id": draft_id, "revision": 1}},
    })
    application_path = "/api/applications/" + record["id"]
    stranger.request(application_path, expected=404)
    inbox = session.request("/api/notifications")
    notice = inbox["items"][0]
    assert notice["kind"] == "followup" and not notice["read"] and record["id"] in notice["href"]
    assert not stranger.request("/api/notifications")["items"]
    for _ in range(2):
        session.request("/api/notifications/read", {"ids": [notice["id"]]}, expected=204)
    assert session.request("/api/notifications")["items"][0]["read"]
    session.request("/api/notifications/settings", {**inbox["settings"], "followup": False}, method="PUT", expected=204)
    assert not session.request("/api/notifications")["items"]
    print("PASS: scoped reminders, read receipts and opt-out", flush=True)
    session.request(job_path + "?kind=job", {"digest": job_preview["digest"]}, method="DELETE", expected=409)
    session.request(application_path, {"expectedRevision": 2}, method="DELETE", expected=409)
    assert session.request("/ready")["ready"]
    print("PASS: private draft save/retry, own lists and second-account isolation", flush=True)

    subprocess.run([sys.executable, "scripts/local.py", "stop"], cwd=ROOT, check=True)
    subprocess.run([sys.executable, "scripts/local.py", "up"], cwd=ROOT, check=True)
    assert session.request("/api/auth/login", credentials)["user"]["id"] == user["id"]
    assert_private_lists(session, documents, draft_id)
    for doc, text_path, old_text, file_path, downloaded in frozen:
        path, kind = document_path(doc), doc["kind"]
        assert "currentversion" in session.request(path + "/text?kind=" + kind)["text"], kind
        assert session.request(text_path)["text"] == old_text, kind
        assert session.request(file_path, binary=True) == downloaded, kind
        assert len(session.request(path + "/versions?kind=" + kind)["versions"]) == 2, kind
    assert session.request(draft_path)["content"] == draft_body["content"]
    continued_body = {**draft_body, "expectedRevision": 1, "templateId": "terracotta-editorial", "content": draft_body["content"] + "\n\n重启后继续编辑。"}
    continued = session.request(draft_path, continued_body, method="PUT")
    assert continued["revision"] == 2 and continued["content"] == continued_body["content"]
    session.request(draft_path, {**continued_body, "expectedRevision": 1, "content": "过期保存不可覆盖"}, method="PUT", expected=409)
    assert session.request(draft_path)["content"] == continued_body["content"]
    print("PASS: restart persistence, historical originals, private draft reopen/continue and stale-save conflict", flush=True)

    session.request(draft_path, {"expectedRevision": continued["revision"]}, method="DELETE", expected=204)
    session.request(draft_path, expected=404)
    for doc in documents:
        path, kind = document_path(doc), doc["kind"]
        impact = session.request(path + "/impact?kind=" + kind)
        session.request(path + "?kind=" + kind, {"digest": impact["digest"]}, method="DELETE", expected=204)
        session.request(path + "/versions?kind=" + kind, expected=404)
    for kind in ["resume", "job"]:
        assert session.request("/api/documents?kind=" + kind)["documents"] == []
    assert session.request("/api/template-drafts")["drafts"] == []
    snapshot = session.request(application_path)["tracking"]["submission"]
    assert snapshot["content"] == draft_body["content"] and "currentversion" in snapshot["jobText"]
    assert session.request("/api/experiences")["items"][0]["title"] == entry["title"]
    session.request(experience_path, {"revision": 1}, method="DELETE", expected=204)
    application = session.request(application_path)
    session.request(application_path, {"expectedRevision": application["revision"]}, method="DELETE", expected=204)
    print("PASS: retained submission after edits, restart and source cleanup", flush=True)
    assert session.request("/api/settings")["usage"]["requests"] == 0
    assert stranger.request("/api/settings")["usage"]["requests"] == 0
    print("PASS: own deletion, empty lists and zero model requests", flush=True)


if __name__ == "__main__":
    run()
