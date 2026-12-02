> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# Career API v0.3 — private native extraction and durable attempts

Implementation contract frozen2026-10-29. See the current extraction verification ledger for actual completion; a contract is not test evidence. Extends v0.2 private-source storage, never ordinary tenant-readable native KB/index ingestion. The private reader extracts source text. The optional v3 capability adds offline OCR for scanned PDF pages.

## Authorized sources and identities

All routes retain `/api/v1/career` native authentication and default-deny API-key routing. Tenant+web-user scope comes only from context. Every source/version/run/output must belong to that exact owner; cross-scope is404. Personal repositories require an active user, active tenant and an explicit active `tenant_members` row. Career authentication uses an existing-member-only role resolver: it does not invoke orphan-home self-healing, RBAC-off or cross-tenant administrator fallbacks. Valid joined-workspace users need no home tenant. Ordinary native routes keep their upstream behavior, including any native membership bootstrap; a subsequent legitimately active membership is current authorization for owned records. This is not a global never-rejoin/revoke policy or a claim that account lifecycle cleanup is complete.

The worker receives only a run UUID, not a user, tenant, file path, URL or document text. Owner/version/hash and membership snapshot are loaded from durable server records; membership is rechecked at claim and completion and while cancellation is polled. Remove/rejoin cannot revive an old member-bound attempt. No tenant administrator, shared-agent grant or execution-tenant pivot provides another user's private source access.

## Exact HTTP routes

Success/native AppError envelopes remain those of v0.1/v0.2. JSON bodies are strict and bounded; unknown owner fields are rejected. Request/response/error/panic content stays outside access logs; private/no-store applies before Auth.

| Method and path | Input | Data / status |
|---|---|---|
| GET `/extraction-capabilities` | — | Capability200 |
| POST `/resumes/:id/versions/:version_id/extractions` | `{idempotency_key: UUID}` | Run202; same intent repeats original run |
| GET `/resumes/:id/versions/:version_id/extractions?limit=20&offset=0` | bounded paging | Run[] +total200 |
| GET `/extractions/:id` | — | Run200, no document text |
| GET `/extractions/:id/output` | — | Output200 only after succeeded; otherwise409 |
| POST `/extractions/:id/cancel` | `{}` | Run200 after durable cancellation; repeat cancelled200, other terminal409 |
| POST `/extractions/:id/retry` | `{idempotency_key: UUID}` | New Run202, parent points to prior terminal attempt |

```ts
type Capability = {
  configured: boolean; ready: boolean; parser_version: string;
  timeout_seconds: 30; max_attempts: 5; max_active_runs: 2;
  reason: string | null;
}
type State = 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled' | 'timed_out'
type Run = {
  id: string; document_id: string; version_id: string; source_sha256: string;
  parser_version: string; status: State; attempt: number; parent_run_id: string | null;
  created_at: string; started_at: string | null; finished_at: string | null;
  deadline_at: string; timeout_seconds: 30;
  error: null | { code: string; retryable: boolean; safe_message: string };
  has_output: boolean; events: { state: State; at: string; code: string | null }[];
}
type Output = {
  markdown: string;
  source_blocks: { start: number; end: number; locator: {
    type: 'pdf' | 'docx'; page?: number; bbox?: number[]; block?: number;
    mapping?: string; partial?: boolean; source_hash?: string; quote?: string;
  } }[];
  metadata: Record<string,string>; // adapter-allowlisted fields only
}
```

Local PDF OCR is an optional v3 reader capability. The default v2 reader
continues returning `needs_ocr` for scanned and mixed PDFs. The v3 result uses
`metadata.coverage = "text_with_local_ocr"` and a decimal
`metadata.ocr_page_count` for 1–8 recognized scan pages. Scanned-page evidence
reports the original PDF page and `partial: true`. Any unreadable scan page
fails the whole attempt as `ocr_unreadable`, with no output to review or use as
diagnosis input. More than eight scan pages returns `resource_limit`.
Native PDF and DOCX text retain `text_only`. The parser version pins each run
and retry. Switching the deployment to v3 enables a new initial chain for an
old source without changing saved v2 evidence.

Generic system task inspection must not expose or individually control Career dispatch IDs, including in base64 pagination cursors. System-operator aggregate worker occupancy and strictly archived transport-record cleanup remain infrastructure operations, not personal run/output access or a user cancellation/deletion API. They do not mutate durable Career runs/outputs and are not an absolute activity-privacy guarantee.

Offsets count Unicode code points/runes, not UTF-8 bytes or UTF-16 code units; the frontend uses `Array.from`. PDF evidence may carry native page/normalized bbox; DOCX carries original structural block indices, never invented pages. Missing mapping remains unknown/partial. Markdown is untrusted source text: display as text, not raw HTML, and never auto-fetch image/other remote resources. Parsed source instructions are data, not commands.

Stable run error codes are `parser_unavailable`, `invalid_file`, `resource_limit`, `needs_ocr`, `empty_document`, `parser_failure`, `queue_timeout`, `execution_timeout`, `access_revoked`, `cancelled`, and `source_changed`. Only unavailable/parser failure/timeouts/cancelled are retryable; native exception text is never the safe_message.

The stable parser protocol identifier initially describes `career-native-v1`; it is not an independent assertion of a deployed build SHA or extraction accuracy. Store server/engine provenance only as supported by actual transport metadata.

## Lifecycle, retry and cancellation

- `queued → running → succeeded | failed | cancelled | timed_out`. Queued may cancel/expire before running. Terminal attempts never return to running.
- `deadline_at` is the queued dispatch deadline (five minutes) until claim, then the actual execution deadline (30seconds from claim). A worker lease and completion CAS prevent stale workers from publishing after cancellation, timeout, source deletion or a superseding claim.
- Retry creates another immutable attempt, never clears a terminal result. Only retryable failed/cancelled/timed_out attempts and chains below five attempts qualify. Missing source/membership is not repaired through retry.
- One initial run per `(version_id,parser_version)`; same idempotency intent replays, conflicting intent409. A successful immutable input/protocol is not arbitrarily rerun; future parser-protocol versions can define a new chain.
- Run rows are durable dispatch intent/outbox. Enqueue happens after commit, not within a transaction that Lite could immediately consume. A startup/periodic reconciler retries queued dispatch and resolves expired queued/running states; process restarts cannot leave a permanent spinner. Redis or the native Lite executor is a transport, not the authoritative status store.
- Queue/worker logs contain run IDs, safe codes and durations only. Never return raw DB/parser errors to the native dead-letter/logger machinery.
- Deleting a source cascades runs/outputs, fences in-flight publication and leaves only minimal idempotency tombstones; no delayed completion may recreate private bytes. No promise is made to recall already downloaded content or physically erase database backups/WAL.

Limits:2 active queued/running attempts per owner;1000 retained attempts per owner; maximum5 attempts per chain;1MiB extracted text and4MiB total serialized output;100MiB retained derived output per owner. Checks use the same owner serialization boundary as original-source writes/deletes. Resource-limit failure is not success with truncated evidence.

## Actual native parser connection

Production must configure a separately trusted self-hosted private reader; absent configuration is genuinely unavailable. Capability readiness performs a bounded authenticated protocol health check; Start/Retry recheck it and return503 if no reader is available, rather than creating a fake successful job.

The intended transport factory is `careerparser.NewFromEnv() (*Parser,error)` with `Configured()` and `CheckReady(ctx)`. It does not inherit tenant-selected parser URLs/overrides or the ordinary `DOCREADER_ADDR`. A dedicated private Python service reuses the repository's native `Parser`, with authentication, no URL/model/override input, anonymous filenames, bounded source/output, job-private temporary storage and subprocess deadline/cleanup. Non-loopback transport requires HTTPS; redirects and ambient proxies must not silently widen transmission. Exact environment/protocol/deployment checks belong in the implementation docs and tests.

Client context cancellation alone is not proof of remote termination. The implementation must use its cancellation protocol plus a bounded server hard deadline and verify cleanup/late-result suppression; do not describe a dropped HTTP connection as successful remote erasure.

## UI meaning

“文本解析完成” means real native text/evidence returned and persisted. It does **not** mean structured resume diagnosis, JD requirement extraction, RAG indexing or model scoring are complete. The output metadata identifies the extraction method. The page shows actual queued/running/terminal states, safe errors, cancel/retry controls, immutable source version/hash and evidence positions. Polling stops or aborts on terminal state, route/version/scope changes and unmount; new navigation must not consume old output. Reload reads durable status instead of using fabricated progress.
