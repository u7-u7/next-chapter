> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# Private extraction storage and recovery

Extends PostgreSQL migrations000135/000136 with000137. This is private Career data, **not native KB/index ingestion**. SQLite AutoMigrate is test-only and does not establish production migration support.

## Authoritative records

- `career_extraction_runs`: immutable owner/source version/hash/parser protocol/attempt identity, membership admission snapshot, status/events, execution lease and durable dispatch intent. Composite foreign keys require parent retry and source version to match the same owner/source/protocol. A partial unique index allows one initial chain per version/protocol; another permits only one child retry per attempt.
- `career_extraction_outputs`: bounded Markdown, source blocks and allowlisted metadata; composite FK to the same owned run, delete cascade. Output is readable only for a current authorized owner after succeeded state.
- `career_extraction_receipts`: per-owner hashed intent and fingerprint. Deleting a run clears its binding/fingerprint but keeps a minimal replay tombstone. The deleted source cannot be recreated by a repeated request.

No filenames, document text or ownership credentials enter the task payload: it contains only `run_id`. Native queue/Lite execution is transport; durable rows, not Redis history, determine user-visible state. Generic operator task views and mutations exclude Career dispatches. Aggregate queue occupancy and atomic archived transport cleanup remain infrastructure operations, not personal-content access.

## Transaction and lifecycle boundaries

Owner quota serialization is shared with source writes/deletes. Source-version checks, current membership locks, run row locks and lease/state conditions fence publication. Deleting a source cascades its runs and outputs; a stale worker must not recreate them through ORM upsert. Completion must use an explicit existing-row update and reject a missing/terminal/expired/cancelled lease.

An admitted run has a five-minute queue deadline, then a thirty-second execution deadline on claim. Terminal state is immutable. Explicit retry creates another attempt (maximum five), with current admission checked again; it never resets an old row. Two active attempts,1000 retained runs and100MiB retained output per owner are bounded separately from original-source quotas. Each output is at most1MiB text/4MiB serialized evidence.

The run itself is the dispatch outbox. Enqueue is after commit, because native synchronous execution may immediately load the row. Periodic reconciliation attempts dispatch every15seconds, resolves stale deadlines and survives lost enqueue acknowledgements. Each persisted dispatch counter produces a fresh transport task ID, while atomic queued→running claim prevents duplicate publication. A queued response is not evidence that a worker has executed.

Membership/user timestamps conservatively fence a running attempt: even an unrelated membership or user update can yield `access_revoked` with an authorization-changed message. This code is intentionally non-retryable in v0.3; a new immutable source version starts a new chain after authorization is current. It does not imply that every such update actually revoked access. Membership-row identity also prevents removal/rejoin from reviving an old attempt.

## Deletion and operational residuals

Durable cancellation precedes a best-effort worker signal. The native private HTTP reader has an authenticated cancellation protocol plus a hard subprocess deadline; client cancellation alone does not prove remote termination. A late response cannot pass the database publication fence. Physical cleanup requires separate service temporary-file and storage checks.

Database cascade/no-search-result is not secure erasure of PostgreSQL WAL/backups, old downloads or host crash remnants. Account/member lifecycle cleanup and monotonic global authorization generation remain separate work; ordinary source deletion does not complete those requirements. Current source/run membership admission is enforced; a query admitted immediately before a concurrent revocation is not promised to retract bytes already read or sent. Full native retrieval/cache/derived-source purge remains gated by `NATIVE_PRIVATE_ACL_DESIGN.md`.

Actual migration/concurrency/transport evidence belongs in `EXTRACTION_STATUS.md`, never inferred merely from these constraints.
