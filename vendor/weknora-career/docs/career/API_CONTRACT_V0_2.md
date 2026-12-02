> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# Career API v0.2 — D2 private source staging

Frozen implementation contract, 2026-10-29. This is **not** a complete D2/product acceptance statement. Existing v0.1 profile/goals routes and authorization remain. See `D2_STATUS.md` for actual tests and the remaining native-RAG gate.

## Security and capability boundary

- Sources live only in dedicated PostgreSQL Career tables and private `bytea` storage, under authenticated tenant + web-user subject. No request field may nominate an owner. Cross-scope resources are indistinguishable from missing resources (404), including downloads, versions, idempotency replay and deletes. API-key/IM/embed identities are not enabled.
- Ordinary native KBs are readable by same-tenant users. **This slice creates no native KB, knowledge, chunk, asset handle, shared-agent source, index entry or public/presigned URL.** Neither a random identifier nor UI hiding is the security boundary.
- Private staging is an interim data path, not a second RAG engine. Native parser reuse can operate on authorized bytes independently of knowledge ingestion. Native RAG/retrieval remains unavailable until all source ACL paths are proven. OpenViking receives nothing.
- Client requests retain D1's current-scope guard before dispatch, final headers, response/error consumption and refresh replay. Switching account/workspace clears drafts, pending private data and blob URLs; full reload is required.
- Application payload/error logs must not contain document contents, original filenames, multipart payloads or parser diagnostics that may contain PII. Responses have `Cache-Control: private, no-store`; downloads additionally use attachment and `X-Content-Type-Options: nosniff`.
- No automatic paid model call, OCR, external parser, job scraping or application submission.

## Shared protocol

Prefix `/api/v1/career`; same success and native AppError envelopes as v0.1. Lists return `{success:true,data:Document[],total:number}`. `limit` default50, range1–100; offset0–10000. UUID IDs; UTC timestamps; positive revisions for updates/deletes.

```ts
type Document = {
  id: string; kind: 'resume' | 'job'; title: string; company: string; location: string;
  revision: number; current_version_id: string; version_count: number;
  created_at: string; updated_at: string;
}
type Version = {
  id: string; document_id: string; version_number: number;
  title: string; company: string; location: string;
  source_kind: 'file' | 'manual'; file_name: string; media_type: string;
  byte_size: number; sha256: string;
  extraction_status: 'not_started' | 'provided'; parser_id: string | null;
  extracted_text: string | null; error_code: string | null; created_at: string;
}
type Detail = { document: Document; versions: Version[] }
type Mutation = { document: Document; version: Version; replayed: boolean }
```

Versions are immutable. Resume `extracted_text`, `parser_id` and `error_code` are null and status `not_started` in this HTTP slice. Manual JD `extracted_text` is exactly the normalized user-provided source, status `provided`, not an AI extraction or verified fact. Lists contain only document metadata, never raw bytes or extracted text. The returned owner-only SHA256 identifies exact source bytes, not a global duplicate-search API.

## Routes

| Method/path | Input | Result |
|---|---|---|
| GET `/resumes`, `/jobs` | limit/offset | scoped Document list |
| GET `/resumes/:id`, `/jobs/:id` | — | Detail |
| POST `/resumes` | multipart: `file`, `title`, `idempotency_key` | Mutation, 201 for first creation |
| POST `/resumes/:id/versions` | multipart: above + `expected_revision` | Mutation, new immutable version |
| GET `/resumes/:id/versions/:version_id/download` | — | original bytes, private attachment |
| POST `/jobs` | JSON `title,company,location,text,idempotency_key` | Mutation, 201 for first creation |
| PUT `/jobs/:id` | same JSON + `expected_revision` | Mutation, new immutable version |
| DELETE `/resumes/:id`, `/jobs/:id` | positive `expected_revision` query | `{success:true}` |

Required title: trimmed1–120 Unicode characters. Company/location: at most120 characters each. Required manual JD text: at most20000 Unicode characters; JSON body at most128KiB. Reject invalid UTF-8/NUL, unknown properties and client ownership fields. Resume uploads accept one file and allowlisted multipart fields only. Total multipart limit11MiB, file limit10MiB. File extension and bounded container preflight must agree with PDF/DOCX; PDF preflight checks the header, not complete PDF validity, encryption or malware. A malformed/encrypted PDF may be stored with `not_started` and must be rejected/diagnosed by a later real parse attempt; ZIP entry/count/expanded-size and unsafe OPC validation is shared with the parser adapter. External media/packages are rejected; inert text-only hyperlink relationships are permitted without fetching. No user-provided filesystem path is used. Detailed validation implementation is recorded in tests/status, not assumed from a browser accept attribute.

Storage limits: at most100 documents per owner,50 versions per document,200MiB of original source bytes per owner. Quota checks and writes share a serialized owner transaction; these bounds are not a claim about WAL, backup or total PostgreSQL disk usage.

Each mutation has an explicit UUID `idempotency_key`, bound to owner, operation/resource and source/body fingerprint. Retrying the same intent must not duplicate a version. Reusing the key with different input is409; creating a new draft/edit uses a fresh key. An uncertain result keeps its key. Deletion removes private blob/text/version rows transactionally; minimal idempotency tombstones must not retain response content or source text and must not recreate deleted data. No claim of physical erasure from database backups/WAL is made.

Update/delete are atomic scope+revision CAS; stale revision409; cross-scope/missing404. Version IDs must belong to the authorized parent. Deleting a resource requires an explicit UI confirmation. Conflict recovery never silently overwrites a new version.

## Parsing boundary, not a fabricated workflow

The independent `internal/infrastructure/careerparser` adapter exposes:

```go
func New(reader interfaces.DocReader) *Parser
func Validate(content []byte, fileType string) error
func (p *Parser) Parse(ctx context.Context, content []byte, fileType string) (*types.ReadResult, error)
```

It reuses the native byte-reader contract, not knowledge ingestion. `New(nil)` is explicitly unavailable. Only a separately trusted self-hosted reader may be injected after privacy/log/retention review; existing remote-reader settings do not automatically authorize external transmission of resumes. File types are `pdf|docx`; the request carries anonymous filename, no source URL, parser overrides or tenant credentials. No images are published. Text/locator bounds and untrusted metadata are validated. Unknown location stays unknown; scanned or partially unreadable sources cannot be marked fully parsed. Context timeout is not a claim of hard termination inside a remote worker or CGO.

No resume parse HTTP endpoint is exposed in this slice. A future endpoint needs persisted attempts, owner/version authorization, input/parser/schema versions, cancellation, timeout, retry/idempotency and bounded immutable evidence outputs. Adapter unit/fixture validation is not end-to-end product parsing or structured-resume analysis.
