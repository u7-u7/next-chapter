> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# D2 private-source storage and transaction design

Migration: `000136_career_private_sources.up.sql` / `.down.sql`, PostgreSQL only. This is additive to profile/goals migration000135 and preserves upstream tables/history. Lite/MySQL do not have a production migration for Career in this slice; SQLite schemas are test fixtures, not a supported installation path.

## Tables and ownership

| Table | Stored data | Key / isolation |
|---|---|---|
| `career_documents` | Resume/job title, current version ID, revision and version count | UUID primary key; owner index `(tenant_id,subject_id,kind,created_at DESC,id DESC)` |
| `career_document_versions` | Immutable original metadata and title/company/location snapshots; manual JD original text; source hash | Unique `(document_id,version_number)`; composite parent FK includes tenant+subject |
| `career_source_blobs` | Original bytes, separate from metadata reads | Version primary key; composite FK binds exact version+document+tenant+subject |
| `career_document_receipts` | Owner-scoped hashed idempotency key, fingerprint and result IDs; deletion tombstone | Composite primary key `(tenant_id,subject_id,request_key)` |
| `career_source_quotas` | One serialization row per owner, no document contents | Composite owner primary key; row lock protects quota-sensitive mutations |

Ownership is always assigned from authenticated context, never request fields. Scope includes both tenant and `web_user:<id>`; tenant admin roles, shared-agent/KB grants and API keys do not confer private-source access. All reads, counts, version retrieval, downloads, mutation/replay and deletion constrain SQL by owner, with persisted-owner checks as defense in depth. Scope columns are not emitted in API JSON.

No table points to ordinary native KB/knowledge/chunk/resource/index records. Consequently no original source is exposed through their tenant-readable APIs in this slice. This is a closed staging boundary, **not** a claim that the full native ACL has been repaired.

## Immutable versions, idempotency and concurrency

1. A write starts a transaction and inserts/locks the owner's quota row. Competing source writes/deletes for the same owner serialize in PostgreSQL, not a process-local mutex.
2. An owner-scoped idempotency receipt is claimed. Its request fingerprint hashes canonical metadata, source SHA256, parent ID and expected revision. Same key+same intent returns the original version without creating another; changed intent returns409. Hashes are not encryption or a public duplicate oracle.
3. New source checks100-document and200MiB source-byte quotas. A new version additionally locks its parent, checks expected revision and50-version limit. The update still uses scope+ID+revision CAS.
4. Document metadata/current pointer, immutable version and byte blob commit together. A DB failure rolls back the receipt and all source writes. Timestamps are UTC at PostgreSQL microsecond precision.
5. Source versions are never updated through the HTTP API. Their `extraction_status` is only `not_started` for files or `provided` for manually entered JD text. A future parser must write a separate immutable attempt/output model, not overwrite the uploaded original or pretend self-reported fields are verified.

There is no source-content global deduplication and no cross-owner existence API. At most10MiB per file,50 versions per document,100 documents and200MiB original bytes per owner. Quotas count original bytes, not database indexes, duplicated text, WAL, backups or actual disk allocation. Receipts/owner rows have no automatic retention eviction yet; lifecycle policy remains required before production rollout.

## Deletion and retention

The delete transaction locks the same owner row and parent, checks revision, deletes all corresponding blob/version/document rows and clears each matching receipt's fingerprint, document and version references. The receipt retains only its scoped opaque key tombstone and timestamp so an uncertain retry cannot recreate a deleted source. PostgreSQL FKs provide additional parent/owner integrity; tests query rows after deletion, not merely an empty UI.

This proves application-level removal of active rows, **not** physical sanitization of PostgreSQL pages/WAL/replicas/backups or files already downloaded. Tenant deletion cascades via the tenant FK; user IDs are subject strings, so account deletion or membership removal does not automatically erase these rows. A future explicit account/member lifecycle purge needs authorization, receipts, cache/index checks and tests. Do not promise it is already implemented.

## Schema limits and verification boundaries

Composite source FKs prevent a blob/version from borrowing another owner's parent. The current-version pointer and content SHA are assigned consistently by repository code; the current pointer is not a deferred database FK and hashes are not independently recomputed by a database constraint. Current public APIs expose no mutation for these internal fields. Quota correctness and CAS are covered by actual multi-connection PostgreSQL tests; whole-upstream migration-chain/deployment validation is separate.

SQL diagnostics for Career operations are suppressed to avoid interpolating PII. Early Career middleware sets private/no-store headers even for auth errors; access logging excludes payloads/raw queries/raw resource IDs and panic values. This does not claim protection against a user deliberately putting personal text into arbitrary request headers or against a database superuser.
