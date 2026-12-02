> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# Career private memory v1 — frozen source contract

2026-10-30. Source contract only; implementation and tests pending. Migration152
is reserved for the storage owner. This is private manual memory management,
not native Recall/RAG/AI extraction or OpenViking integration.

## State and limits

Create(user-written kind/content/source_refs) yields revision1 pending and
origin=manual_candidate. Kind is profile/preference/fact/task (native constants,
user labels only). Confirm(expected_revision, explicit_confirm=true, key) creates
the next immutable revision confirmed; confirmed_revision equals that new
revision. Confirm requires pending; already-confirmed new-key requests conflict.
Edit(kind/content, expected_revision,key) creates next pending revision and clears
confirmed_revision, even if formerly confirmed. Source refs are immutable for
this contract: changing/adding/removing sources requires an explicit new candidate,
not covertly inheriting earlier confirmation. Historical confirmed revisions are
viewable, never automatically context eligible.

Content is nonblank valid UTF8, <=300 Unicode code points, no silent trimming,
normalization, truncation/redaction. Normal authorized career private information
is accepted. Unsupported control/bidi and actual credential patterns are rejected;
no claim of comprehensive secret detection. No model or embedding calls.
Max100 records/owner,100 revisions/record,5 distinct source refs,16KiB request,
64KiB snapshot,100MiB owner retained historical bytes. Limits reject atomically,
never prune old snapshots to fit. Replay successful receipts before new capacity
or CAS, but always recheck owner/member/source accessibility.

## Sources and current meaning

Tagged unions, reject foreign fields/nulls:
- match_requirement: report_id (UUID), revision (>0), requirement_id (existing ID).
- interview_review_dimension: run_id(UUID), dimension_id(existing dimension).
- roadmap_checkin: roadmap_id(UUID), revision (>0), checkin_id(UUID).

All sources are real immutable saved revisions/successful outputs resolved by
server; no quote/owner/hash accepted. Multiple independently accessible refs are
allowed, no inferred universal shared basis. Empty array is purely manual.
Match evidence does not turn unknown into a skill gap. Interview review is
subjective_feedback, roadmap checkin self_reported, match requirement_evidence.
Checkin must exist in the selected saved roadmap snapshot. Revoked current checkin
can still be viewed as historical evidence but is flagged CheckinRevoked/Changed.
Match/interview underlying source revisions and roadmap current revision changes
also set live SourceState.Changed. Confirmation means user chose to remember this
shown historical claim, not objective current truth or proven skill mastery.
No ContextEligible field exists: context_use=not_connected for all versions.
A future Recall must gate current confirmed revision AND source validity/change,
not merely test status. Do not rewrite user text to invent changed-source meaning.

Owner/member/source authorization is checked on every list/detail/history/write.
Any referenced source root deletion cascades the whole memory/all revisions/links,
including older source references. Pure manual records are not linked to unrelated
sources. Source loss is hard404/403, not a changed-state escape hatch.

## HTTP

Private web subject only; deny API keys, canonical path/key UUID, strict duplicate/
unknown/null JSON, bounded body, early no-store, suppress private payload logs.
Success uses normal {success:true,data:...}; error messages never echo content.

- POST /api/v1/career/memories ->201 View; create body kind,content,source_refs,key.
  The key field spelling is idempotency_key in all requests.
- GET /memories?limit&offset ->200 {items,total,limit,offset}.
- GET /memories/:id[?revision=N] ->200 View. Omitted latest; explicit N>=1.
- PUT /memories/:id ->200 View, kind/content/expected_revision/idempotency_key.
- GET /memories/:id/revisions?limit&offset ->200 {items,total,limit,offset}.
- POST /memories/:id/confirm ->200 View, expected_revision/explicit_confirm/key.
- POST /memories/:id/reject ->200 DeletionResult, expected_revision/key.
- DELETE /memories/:id ->200 DeletionResult, expected_revision/key.

Reject requires current pending and erases all private current/history data;
cancel in UI is explicit reject, not merely closing preview. Delete permits either
status. Both return only deleted=true/database_state=db_absence_verified,
index_state=not_indexed/external_publication=never_published/cache_state=not_used.
DB absence must be actually checked after deleting current/revisions/links.
This is not proof about WAL/backups/downloaded copies or index purge.
Opaque delete/reject fingerprints support samekey success recovery without old
private bodies. Other old keys become tombstoned, cannot recreate erased data.
Samekey different payload409. No receipt-only recovery endpoint is claimed.

Validation422, CAS/state/key conflict409, missing/foreign/deleted404,
private identity401/403, quota409; no automatic retries/newkey. On auth loss UI
clears private pending requests and keeps only opaque uncertain state, then explicit
read-only reconciliation rather than guessing resubmission.

## Layer ownership and minimum verification

Types/interfaces: build_generation_disclosure. Repository/migration152: assigned
storage worker. Pure validation: separate domain worker. HTTP/service: disclosure.
UI: dedicated worker. No worker touches ordinary native MemoryService tables.
Domain proposal: ValidateContent(types.CareerMemoryContent) error and
ValidateSources([]types.CareerMemorySourceRef) error; server source existence and
lifecycle stay repository responsibility. Strict input checks repeat in repo.

Real PG candidate→confirm→edit pending→history→reject/delete, receipts/tombstones,
quota, Bob/APIkey isolation, source deletion/revision/revocation, DB absence
counts; HTTP and UI races/unknown writes. Synthetic fixtures only. No test execution
is implied by this contract. Future provider/model integration remains full scope.

## 169原生用途与期限

旧确认/缺usage_policy只允许私有保存，不自动授权上下文。确认支持可选不可变usage_policy:{purposes,use_until}，默认无用途；明确选择后最多720小时，编辑清空，未来使用必须当前修订/用途/期限有效。具体HTTP、兼容和迁移边界见[原生策略](MEMORY_USAGE_POLICY.md)及[实际验收](MEMORY_USAGE_POLICY_ACCEPTANCE_2026_11_06.md)。用途期限不同于正文保留/擦除，模型与外部发送仍独立同意。
