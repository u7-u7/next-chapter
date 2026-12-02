# Private native DocReader transport

This opt-in service reuses this repository's `docreader.parser.Parser`. It is not a new extractor, native KB, RAG index or public upload API. The authenticated Career backend must authorize tenant + subject + immutable source version **before** sending bytes.

## Run on a trusted Linux host

Install the repository's `docreader/pyproject.toml` dependencies in an isolated Python environment. The verified development interpreter is `/tmp/career-parser-venv/bin/python`; that ephemeral path is not a deployment dependency.

Supply `CAREER_PRIVATE_DOCREADER_TOKEN` through the deployment secret mechanism to **both** backend and service. It must contain 32–512 printable ASCII characters, no spaces. Do not put it in source files, command-line arguments, browser code or logs.

```sh
# TOKEN is already populated securely in this process environment.
python docreader/private_service.py --host 127.0.0.1 --port 50052

# Backend environment (restart backend after configuration):
CAREER_PRIVATE_DOCREADER_ADDR=http://127.0.0.1:50052
CAREER_PRIVATE_DOCREADER_TRANSPORT=httpv1
# CAREER_PRIVATE_DOCREADER_TOKEN is the same private service credential.
```

`NewFromEnv()` returns an unconfigured parser when no private configuration exists. Partial/invalid configuration fails closed with a generic error. No tenant override, general `DOCREADER_ADDR`, cloud API credential, HTTP proxy, or remote fallback is inherited. `Configured()` is not a health claim; `Ready()` / `CheckReady(ctx)` perform an authenticated, protocol-version-checked GET without a document.

HTTP is accepted only for literal loopback addresses. Non-loopback deployment requires HTTPS with ordinary certificate and hostname validation. The service refuses a non-loopback bind without `CAREER_PRIVATE_DOCREADER_TLS_CERT` and `CAREER_PRIVATE_DOCREADER_TLS_KEY`; an operator may instead use a reviewed TLS reverse proxy to a loopback service. Go redirects are rejected and proxies disabled. Do not expose this service directly to browsers or the public Internet. The shared service credential is an infrastructure trust boundary, not user/tenant authorization.

## Wire and controls

- `GET /health`: authenticated; fixed service identifier and readiness only.
- `POST /parse/<32 lowercase hex request ID>`: authenticated `application/octet-stream`, exact bounded Content-Length, `X-Career-File-Type: pdf|docx`; no filename, URL, configuration overrides, OCR/model or storage arguments.
- `DELETE /parse/<ID>`: authenticated cancellation fence; handles cancellation arriving before dispatch and kills an active request's process group. Client cleanup uses a separate 2-second context. The client's cancelled context **alone** is not proof of remote termination or erasure.
- Native parsing runs in a fresh process per request with a private mode-0700 directory, sanitized environment, no inherited API/service keys/proxies, generic errors, suppressed parser logs, and no image publication. Asset payloads and arbitrary locator metadata are removed, but Markdown remains **untrusted text**: consumers must not automatically render HTML or fetch remote/local resource references.
- At most two admitted body/parse requests and 32 handler connections. Local OCR mode admits one body/parse request at a time. Excess work returns busy. Input 10 MiB, DOCX 1024 entries / 8 MiB per entry / 32 MiB expanded; PDF at most 100 pages. ZIP paths, relationships, macros/embedded packages, DTDs and XML bounds are validated. Standard inert http(s)/mailto hyperlink relationships are allowed; external media/templates/packages and implicit external targets are rejected.
- Text 1 MiB, at most 10,000 source blocks, response strictly below 4 MiB. Child stdout uses a private file, not unbounded parent buffering. Linux child limits: 2 GiB virtual address space, 25-second CPU budget, 25-second wall deadline, 4 MiB per-file write limit. Large native fallback temporary files may therefore be rejected rather than parsed. RPC deadlines are separate from process termination controls.
- Normal completion, parser failure, cancellation and timeout remove the per-request directory. Use encrypted/volatile private storage, no backup of temporary files, an unprivileged service account, OS/container egress denial, and appropriate supervision in production. Python network-call guards are defense in depth, **not an OS sandbox**. SIGKILL/host crash, filesystem failure, storage backups/WAL, and previously downloaded copies are not covered by a secure-erasure claim.

## Verified, not implied

`TestCareerPrivateRealHTTPService` starts the actual deployable service and drives the production Go transport over loopback TCP using synthetic PDF/DOCX documents. It covers authentication, born-digital PDF locators, DOCX native structural alignment, inert hyperlinks without network fetch, scanned/OCR-required and malformed/encrypted files, cancellation fences, active cancellation and temporary-file cleanup. Run with `CAREER_NATIVE_PYTHON` pointing to the dependency-equipped interpreter. Without it, this integration test explicitly skips.

Python `test_career_private_service` checks actual isolated sleeping-child kill/cleanup and pressure controls. PDF positions are native-reported with bounds checks. Resume diagnosis, user review and RAG ingestion are separate application flows.

## Evidence protocol version and legacy results

`GET /health`, every successful parse response's `Metadata.parser_version`, and
Go `Parser.Version()` must match. The default is `career-private-docreader/v2`.
Both v2 and v3 preserve conservative boolean native `Partial` limitations and
discard arbitrary Mapping/Quote claims. A mismatched service or success response
is unavailable to the client. `CAREER_PRIVATE_DOCREADER_TRANSPORT=httpv1`
continues to select the HTTP transport.

Old immutable v1 extraction runs/text remain history; do not rewrite them or
claim they gained v2 coverage. A new v2 parser-version chain can re-extract the
same source. Structured review conservatively marks located legacy/unknown
resume evidence partial (unlocated stays unknown), never full. For Word,
re-alignment cannot safely identify native partial-warning scope across changed
segmentation, so any native Partial marks all re-aligned Word blocks partial.

The `testdata/private_partial_service.py` bootstrap is test-only: native synthetic
PDF/DOCX parsing is real, but the Partial flag (and a marker block when native
Word supplies none) is deliberately injected to verify propagation over the
real service/client. It is not evidence of natural parser accuracy and is not
enabled by any production configuration.

## Local PDF OCR

Set `CAREER_PRIVATE_DOCREADER_OCR=true` on both the private reader and its backend.
With `docker/compose.career-full.yml` the same setting is forwarded to both services.
Finish existing extraction runs before switching modes and restart both processes.
The active parser version becomes `career-private-docreader/v3`. A source
with an old v2 attempt can explicitly start a new v3 chain. Old results and retry
bindings remain tied to their original version.

- The existing PDF router identifies scan pages. Those pages use the locked
  RapidOCR CPU engine and hash-checked bundled PaddleOCR-derived weights.
  Rasterization and recognition stay inside the original isolated subprocess.
  The request takes no model name, URL, OCR flags or external credentials.
  Model files are verified locally before use. See the [bundled model notice](../../../licenses/rapidocr-MODEL_LICENSES.md).
- Recognize up to eight scan pages per PDF, with a maximum render edge of
  1800 px, within the existing CPU and wall deadlines. Use the standard
  reader's 2 GiB container memory budget. A blank scan or a detected line
  below the recognition threshold returns `ocr_unreadable` with no text.
  The result covers the reader's scan classification and detected text.
  Faint or undetected writing, photos, handwriting and complex layout can still
  be missed. Review the text against the original PDF.
- Mixed PDFs retain native text and locators in page order. Scan text carries
  original page numbers and `partial=true`, without fabricated word boxes.
  `coverage=text_with_local_ocr` and `ocr_page_count` identify the result.
  `text_only` remains the coverage for born-digital PDF and DOCX.
- `TestCareerPrivateRealHTTPServiceLocalOCR` exercises real bilingual OCR,
  mixed page order, unreadable pages, oversize scans and file validation using
  the documented Linux interpreter.
