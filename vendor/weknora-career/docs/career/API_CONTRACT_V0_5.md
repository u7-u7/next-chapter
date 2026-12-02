> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# v0.5 implementation contract — reviewed evidence coverage, not hiring prediction

Frozen for the next independent implementation while v0.4 UI/integration verification finishes. It does not make `/career/match` available yet. The pure arithmetic core in `internal/infrastructure/careermatch` has no domain authorization, semantic entailment, persistence or UI; its newest outward-rounding regression awaits the integrated verification pass. Full PRD scope remains unchanged. An unavailable frontend verification session is a real open gate, not a reason to claim completion or to stop all independent backend work.

## Product semantics

Compare one exact owned resume structured revision with one exact owned JD structured revision. The initial report contains the JD's **confirmed `jd_requirement` claims**, all with weight1 and stateunknown. Other/unconfirmed/rejected JD claims are excluded visibly and counted; the report must say it covers only the selected confirmed requirements, not pretend to be a complete analysis of the job. At least one confirmed JD requirement and one confirmed resume claim are required.

There is no automatic claim that matching words prove capability. A user reviews each requirement, assigns an explicit importance weight1–5, maps confirmed resume claims and provides a reason. Literal text, manual self-report and user confirmation retain their original meanings; none independently verifies qualifications. Any later model recommendation is separate/unconfirmed and must not silently overwrite user decisions. No paid model call is required for this usable manual-review workflow.

Decision `supported` needs1–10 confirmed owned resume evidence IDs and a reason; `partial` also explains the missing part. `gap` is an explicit reviewer conclusion with a reason, no supporting evidence IDs; missing information must stay`unknown` rather than becoming gap. Unknown has no support IDs and an optional note. This is personal preparation, not an employer-facing automated hiring decision; no protected-attribute/school prestige scoring feature or outcome probability is inferred.

## Deterministic transparent rubric

Rubric `reviewed-evidence-coverage-v1`: supported earns weight; partial earns half; gap earns0; unknown is unresolved [0,weight]. All selected requirements remain in the denominator. Return integer half-units and basis points (10000=100%), lower supported coverage, upper coverage if unresolved requirements later become supported, and reviewed fraction. These are rubric bounds, not confidence intervals or objective skill accuracy. With all requirements unknown, score isnull and UI says待核对. The score is never labeled录用概率,就业成功率or客观能力准确率.

The score covers the chosen immutable material only. The UI must show excluded/pending JD counts, manual-vs-literal evidence, every weight/contribution, exact source/version/structured revision and limitations; no unexplained single large number. Evidence IDs must be resolved and checked by the domain service before invoking the arithmetic helper.

The reviewed fraction is **weight-based**, separately from assessed-count/total-count. Display score rounds half-up; strict lower/upper display bounds round outward. Exact half-unit totals are authoritative. With no unknown weight, show a single rounded score, not a spurious uncertainty range caused by rounding. This step does not automatically identify every sensitive requirement in arbitrary JD text: it adds no inferred demographic/prestige features or hidden weights. Users must explicitly reject/remove non-scoring JD claims before freezing their comparison; an automated sensitive-attribute exclusion classifier is not claimed.

## Proposed routes and records

All paths under `/api/v1/career`, existing strict private Auth/no-store/log/scope protections. Source changes never silently migrate old evidence.

- POST`/matches`: `{resume_structure_id,resume_revision,job_structure_id,job_revision,idempotency_key}` → current report201, initially unknown. Same key returns same report's current revision, conflicting intent409; no regeneration.
- GET`/matches?limit=20&offset=0`: private summary rows+total.
- GET`/matches/:id?revision=N`: current or immutable historical report. Source/live current membership rechecked. Current-vs-pinned review metadata is separate from immutable report content.
- PUT`/matches/:id`: `{expected_revision,assessments:[{requirement_id,weight,status,evidence_claim_ids,reason}]}` → new immutable report revision200. Every pinned requirement must appear once; unknown defaults only at creation, not omitted-update loss. Client cannot send score/provenance/source/owner fields.
- GET`/matches/:id/revisions`: bounded revision summaries.
- DELETE`/matches/:id?expected_revision=N`: confirmed CAS deletion of report/history, not its source documents; minimal idempotency tombstone prevents revival.

Report basis pins both structure IDs/revisions plus their document/version/source/text hashes. Report rows store only requirement/evidence claim IDs and review decisions, not duplicated full source text. UI loads exact pinned structure snapshots through existing private APIs and validates bindings before displaying quotes. Snapshot includes rubric version, per-item contributions, totals and counts of eligible/excluded/pending JD claims so a small selected subset cannot masquerade as full-job coverage.

Claim identity is the tuple `(structure_id,pinned_revision,claim_id)`, not a global UUID lookup: deterministic claim IDs may recur in independently generated sets. Confirmation status is that exact pinned revision's decision. If the latest structure revision differs, return a separate stale-review notice; do not relabel historical confirmation as current, silently replace evidence, or recompute a historical report. Include excluded JD IDs with disjoint reasons `pending`, `rejected`, `confirmed_other`; total claims must equal eligible requirements plus exclusions. DELETE replay after its minimal tombstone returns404, consistent with deleted-source replay, never silently creates a new report.

## Persistence/limits

Proposed next migration000139: immutable match basis/current revision, append-only snapshots, owner-scoped receipts. Source/structure deletion cascades reports/history; independent report deletion clears receipt references/fingerprints. Composite set+owner bindings plus exact snapshot-revision FKs must prevent cross-owner or wrong-revision association. Verify both source lifecycles again within the existing owner serialization boundary before every write; a stale submit must not recreate a deleted report.

At most200 reports per owner,50 revisions each,200 requirements,10 evidence references per requirement,2000 Unicode codepoints per reason,1MiB request/snapshot and100MiB retained match snapshots per owner. No automatic history deletion or silent truncation. Storage limits422, request-body limit413, staleCAS409, cross-owner/missing404, revoked403, unavailable storage503. Every returned source/claim must remain authorized even when an index/cache/old browser response is stale; no native KB/index write in this step.

## Acceptance to implement

Actual PostgreSQL migration/CAS/idempotency/deletion/isolation/revocation; forged structure/claim IDs, unconfirmed/rejected evidence and incomplete/duplicate requirement lists; reproducible weighted totals, unknown-vs-gap/null score, unsupported evidence errors; source deletion and review-version change after report creation; native PDF/DOCX extraction→structured confirmation→JD review→coverage report persistence. UI create/review/save/history/delete, conflict recovery, scope/navigation invalidation and dirty-draft preservation, accessible contribution display. Full model semantic matching and native-private-RAG acceptance remain separate open gates, not faked by this deterministic/manual workflow.


## 前端已知访问失效的展示清理

匹配报告、绑定来源、历史、保存、创建或删除收到明确 401/403/404（含对应 API
错误码）时，清除本页报告、原文证据、选择、草稿、历史与列表缓存，取消待处理读取，
重新挂载来源选择器，防止旧子组件或迟到请求恢复私人信息。已清除列表不等于已确认
空列表，需显式刷新核对。409、输入错误与不确定网络/5xx 不按访问失效处理，保留
草稿供核对。该行为无法撤回用户已经看过或下载的内容，不代表物理擦除。
