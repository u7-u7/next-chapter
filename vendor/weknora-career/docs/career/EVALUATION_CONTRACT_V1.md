> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# Private evaluation foundation — frozen contract v1

**Status: migration 153 manual-observation foundation implemented.** This contract
does not execute providers; migration 172's separate
[live-run contract](EVALUATION_LIVE_CONTRACT.md) now covers real retrieval batches.
The confirmed-memory catalog extension is documented separately in
[EVALUATION_MEMORY_CONTRACT.md](EVALUATION_MEMORY_CONTRACT.md); it does not turn a
manual observation into a verified provider execution. Authoritative DTOs/interfaces are
`internal/types/career_evaluation.go` and `internal/types/interfaces/career_evaluation.go`. Scope: real private dataset/version management, explicit
human golden annotations, manual observation import and deterministic metrics.
No provider execution, model call, normal KB write, fake retrieval, or synthetic
production result. Manual labels never become verified live execution provenance.

## 1. Why a separate private boundary is necessary

Existing `service/evaluation.go` creates ordinary knowledge bases, indexes passages,
selects default models, runs KnowledgeQA, logs questions, and retains task results
in memory with tenant-only access checks. `DatasetService.GetDatasetByID` loads the
default local sample parquet rather than a private selected dataset. Do not invoke
these services from Career. `metric_hook.go` maps results by substring against only
GT passages and drops unmatched results; this biases precision/rank. Do not reuse
that mapping. Pure metric formulas/tests are reference material, not automatic
approval of their input semantics or empty-set behavior.

Reuse Career's owner/member transaction lock, fixed source resolution, source
lifecycle deletion, strict private HTTP envelope, idempotency and snapshot patterns.
149's search-only callback does not grant evaluation write permission.

## 2. Aggregate model

1. Dataset root: scoped owner, ID, current revision, title, timestamps.
2. Immutable dataset revisions: title, ordered evidence catalog, ordered cases,
   revision and schema version. Every edit is a full bounded replacement plus CAS.
3. Append-only source dependency union for every retained dataset revision.
4. Immutable observations: one complete batch of observations against exactly one
   dataset revision; content digest, metric algorithm version, resulting per-case
   counts and summary. Metrics computed server-side in the same write transaction,
   without a queue/model. Database commit success is not a successful provider run.
5. Opaque scoped receipts for all writes/deletes. Successful deletion replay keeps
   only the minimum deletion fingerprint; other old mutation keys tombstone404.

Keep storage tables distinct from ordinary knowledge/chunks and native evaluation
memory. No generalized benchmark workflow engine or judge-provider abstraction yet.

## 3. Evidence catalog and golden annotations

An evidence item has a stable canonical UUID and client-selected source identity:
`document_kind`, `document_id`, `version_id`, optional `extraction_run_id`, and
Unicode codepoint `[start,end)` span. Server resolves and freezes the exact owned
`CareerStructureBasis`: document/version/extraction, source and text hashes,
provenance/parser version. Server derives quote/hash/locators from exact source.
Client cannot submit owner, hashes, quote or authorization assertions.

Use existing source resolver rules: resume requires its successful owned extraction;
job uses its supported immutable text source. Do not claim arbitrary PDFs or KB
files are supported. No need to create a structure set just for evaluation.
Evidence ID cannot be rebound to another source/span in any later revision; retired
IDs cannot be reused. Reject duplicate exact source/span entries even with different
IDs, preventing multiple copies of the same evidence inflating relevance. Distinct
overlapping spans remain distinct **evaluation units**, not merged automatically;
this is catalog-unit recall, not document-wide or semantic recall.

Catalog includes relevant AND irrelevant candidate evidence. Retrieval observations
may reference any catalog item, never only the golden subset. An observed result
outside the catalog is rejected explicitly, not silently removed; user must create
a new dataset revision with the candidate represented before importing that batch.
This is a bounded annotated-corpus benchmark, not arbitrary live chunk evaluation.

Each case: stable case ID, question, annotation state `unlabeled` or
`human_confirmed`, relevant evidence ID set, optional reference answer. Unlabeled
requires empty relevance and no reference answer. Human-confirmed may have an empty
relevant set, meaning annotator found no relevant catalog evidence, not universal
proof of no answer. Explicit user action confirms annotation; never invent human
confirmation from AI output. Reference answer is a human-provided comparison aid,
not verified truth. Case/evidence text is not normalized or silently trimmed.

Edits may alter question/golden under the same case ID only in a NEW revision;
old observations always resolve the old revision. Evidence identity itself remains
immutable. Removing any source/case from the current catalog does not remove its
historical dependency. A manual dataset with no source catalog cannot acquire linked
private sources later; create a new linked dataset explicitly. Linked datasets remain
linked even if a later revision temporarily has no current references.

## 4. Manual observation import, not a live run

Each batch has `origin=manual_observation` fixed by server, exact dataset revision,
metric version fixed by server, one selected `k`, and user-reported provider label.
The label is inert text, unverified and never interpreted as an actual Native/OV
execution identity, model setting, URL, queue target or credential.

Batch contains exactly one entry for EVERY case in that dataset revision:
- `observed`: ordered evidence IDs (all original ranks, no duplicate IDs), optional
  answer text, citation entries, optional reported latency milliseconds.
- `not_observed`: no results/answer/citations/latency; safe reason enum.

No missing-case inference. Empty observed results are an actual reported empty
retrieval, different from not_observed. Keep all submitted ranks even beyond k;
metrics evaluate only first k. Reject duplicate evidence IDs instead of deduping and
changing ranks. No model, retriever, HTTP fetch, DNS, resource preview, automatic
observation, or background retry occurs.

Citation entry identifies an exact answer codepoint span and evidence ID, with human
support judgment `unreviewed|supported|unsupported`. Answer span must exist; evidence
is resolved from the frozen authorized catalog. No duplicate identical answer-span/
evidence tuple. An explicit import confirmation covers the user's stated judgments;
these remain human judgments, never system-certified entailment. Citations need not
be retrieval hits (outside-top-k citations are retained, not removed).

No answer implies no citations. Source quote positioning is a validated reference
invariant, not an independently measured semantic correctness score. Display resolved
citation counts and coverage; do not advertise a guaranteed100% citation accuracy
merely because malformed references were rejected at import.

## 5. Deterministic metrics, denominators and nulls

Proposed algorithm `career-catalog-eval-v1`, k1..100. Let G be unique golden IDs,
R ordered observed IDs, prefix R[:min(k,len(R))], H its intersection with G.
For observed + human_confirmed + nonempty G:
- Precision@k: |H| / k; unfilled slots count as misses. Show returned count as well.
- Recall@k: |H| / |G|.
- ReciprocalRank@k: 1/(first relevant original rank), or0 if none.

Unlabeled, not_observed, or confirmed-empty G => these three values null with explicit
reason (not0, not100%). Confirmed-empty cases and their result counts remain visible
as a separate diagnostic; do not silently discard them from reports. No NDCG until
explicit graded relevance exists, no answer-quality score from BLEU/ROUGE/model judge.

Citation support: supported/(supported+unsupported), null if denominator0, with
judged/total citation coverage and all three counts. An uncited answer is not100%
correct. Position resolution counts and human support metric are separate fields.
No overall scalar conflating retrieval, answer quality and citation support.

Dataset summary exposes eligible/total cases and observed/not_observed/unlabeled/
confirmed-empty counts. Retrieval macro average only eligible cases, with its exact
denominator; never hide missing observations. Citation pooled judgment counts plus
coverage are labeled pooled, not confused with macro average. Store exact integer
numerators/denominators; derive bounded display ratios without premature rounding.

Latency is `reported_latency_ms`, user-reported/unverified; missing remains null.
Only report count/range/mean over supplied values, not a measured provider SLA. Any
server clock measurement is separately named metric-compute duration, not retrieval
or model latency. No server timing measurement is necessary for initial acceptance.

## 6. Lifecycle, immutability and privacy

All current/history reads and mutations reauthorize current owner/member and the
UNION of retained source dependencies under existing Career locks. Source updates
never silently rebind hashes; expose live changed-source metadata separately.
Deletion of any linked source document/version/extraction atomically deletes the
whole dependent dataset and observations/history, clears private receipt pointers,
retains opaque tombstones. Never auto-detach into a manual dataset. Manual-only
fixtures remain independent of unrelated source deletion. Deleting an observation
removes that observation but does not weaken dataset history's source union.

Receipt recovery precedes new CAS/quota checks, validates identical operation/path/
body fingerprint, and rechecks live sources before returning the original immutable
result. Same key altered input409, same key after source/aggregate deletion404.
Privacy deletion requires current identity/owner and CAS but not readable historical
source content, successful metric parsing, or spare quota. SQL row deletion is not
secure erasure of backups, WAL or downloaded exports.

## 7. Proposed small HTTP surface

Private Career web-user identity, API keys denied, no-store/nosniff and suppressed
private logs; strict unknown/duplicate/null/UTF8 rejection. No raw owner/provider
configuration fields. Standard success/data envelope and existing safe errors.

- POST `/career/evaluation/datasets`: full initial content + explicit confirm/key.
- GET collection: bounded summaries; GET `/:id?revision=N`: fixed historical content
  with live source state; GET `/:id/revisions`: bounded summaries.
- PUT `/:id`: full content + expected revision/explicit confirm/key.
- DELETE `/:id`: expected revision/key; clears all owned descendants.
- POST `/:id/observations`: exact dataset revision, complete manual batch, explicit
  confirm/key; returns immutable observation with computed report.
- GET `/:id/observations` and `/:id/observations/:observation_id`: list/detail.
- DELETE observation: explicit key (immutable target, no mutable revision needed).

Paths are proposals under `/api/v1`; parent freezes final vocabulary before DTOs.
No separate run/start/recompute endpoint and no update-in-place observation. Corrected
observation is a new explicit import; previous result is unchanged. Compare views
only compare same dataset revision/k/algorithm/origin; reported provider labels stay
unverified. Live Native and OV buttons unavailable with concrete reasons.

## 8. Proposed limits and tests before acceptance

Initial bounds: 20 active datasets/owner;100 revisions/dataset;100 evidence items and
50 cases/revision; question2000 codepoints, reference/answer8000;100 results and50
citations/case;100 observation batches/dataset; provider label100 codepoints;
reported latency integer0..86400000 or absent; source spans1..4000 codepoints.
Request2MiB, persisted snapshot/report4MiB, total retained private bytes100MiB/owner,
10000 receipts. Validate summed serialized bytes, not just record counts. Deletion
and existing-key recovery remain possible at capacity. All limits need final parent
confirmation and must be shared across HTTP/domain/storage/UI.

Required real closed loop: create source-backed dataset, confirm golden, import
manual observation, calculate/store/retrieve per-case+summary, edit new dataset
revision, verify old report unchanged, delete linked source and verify every private
read and stale write denied. Synthetic fixtures are testing only, not production runs.
Hand-check G={A,C}, R={B,A,D}, k3 gives precision1/3, recall1/2, RR1/2; include empty,
unknown, duplicate, outside-catalog, unicode spans, missing-case, unsupported citation,
quota, same-key concurrent replay, member revoke and source/delete races. Browser UI
must visibly label manual import, unverified provider/latency, human judgments, null
coverage, unavailable live providers. Unit tests alone are not full-product acceptance.

## Pending full-product work

Native private BM25 statistics isolation/extension/index publication is unavailable;
Native vector/hybrid, full private Agent and OpenViking adapter are not integrated.
No actual live provider recall, citation entailment accuracy, model runtime latency,
Native-vs-OV causal comparison, or automated answer-quality evaluation is delivered
by this foundation. This plan does not open their capability gates.

## Authoritative freeze amendments (override proposal wording above)

1. Approved limits are the named CareerEvaluation constants. Title200 Unicode points;
   all IDs canonical lowercase nonzero UUIDs. Revision1..100. Input text uses existing
   private UTF8/control/bidi-safe validators, no trim/normalization. Empty arrays are
   allowed where meaningful but JSON null is rejected for every input except the
   required nullable `reported_latency_ms`; `extraction_run_id` may be omitted only
   for non-extraction sources, never explicit null. All other DTO keys required.
2. Case reference_answer is a required string (empty means absent). Every observation
   entry requires case_id/state/reason/retrieved_evidence_ids/answer/citations/
   reported_latency_ms. observed has reason=""; not_observed requires one of
   not_attempted/output_unavailable/manually_omitted and empty arrays/answer, latency
   null. Its citations cannot acquire judgments or invented observations.
3. Citation support is human judgment with answer_start/answer_end/evidence_id/support.
   Source quote is derived, not accepted. Source locating counts are validated
   invariants, not a semantic-accuracy score. Individual case report carries exact
   integer p/q and derived display value. Zero-hit eligible RR is0/1, never0/0.
   Ineligible metric null reason precedence: not_observed, then unlabeled, then
   no_relevant_gold. Annotation summary counts are independent of observation counts.
4. Macro ratios are means of eligible per-case ratios, not pooled fractions. Preserve
   exact per-case integers and eligible count. Use big.Rat or another overflow-safe
   method; no int64 denominator LCM across50 cases. Floating values are derived
   display only. Pooled citation metrics have their own explicit field name. A zero
   citation denominator yields null support/coverage. Latency is reported_unverified.
5. Duplicate catalog identity uses document ID + version ID + resolved text SHA256 +
   start/end. Different extraction runs cannot double-count the same text span.
   Still retain each actual authorization dependency in the source union. Same
   evidence ID cannot change any source identity/run/span across history; retired IDs
   cannot return. Reusing a retired span under a new ID in a later revision does not
   authorize dropping its old source dependency; no duplicate units within a revision.
6. Final HTTP prefix `/api/v1/career/evaluation/datasets`; path names in section7
   append to this. List/revisions/observations pagination: default limit20 offset0,
   limit1..100 offset0..10000; `{success:true,data:{items,total,limit,offset}}`.
   Other success returns `{success:true,data:object}`; delete `{success:true}`.
   Create dataset/import observation201; other successes200. Standard401/403 private
   identity/member;404 foreign/deleted/source-inaccessible;409 CAS/key/identity conflict;
   422 shape/bounds/domain failure. No raw errors, submitted private text or owner IDs.
   No extra query keys. GET dataset revision omitted means latest, explicit1..100.
7. Observation import pins an existing immutable dataset revision, not necessarily
   the current revision; replay returns that original observation. No mutable
   observation CAS. DeleteObservation owns both path dataset and observation IDs;
   exact same delete-key replay succeeds, all prior import keys tombstone404. Dataset
   delete cascades every observation, including those whose current UI is not selected.
8. Dataset must have1..50 cases,0..100 evidence. Empty evidence is allowed for a manual
   dataset, but cannot later become linked. No fake default examples on create. Input
   origin/provider_verification/algorithm/report/source_state/owner are forbidden.
   ProviderLabel may be empty; when present it is inert text and remains unverified.
9. Repository constructor: NewCareerEvaluationRepository(db *gorm.DB). Service:
   NewCareerEvaluationService(repo interfaces.CareerEvaluationRepository). Pure domain
   package internal/careerevaluation exposes:
   ValidateContent(types.CareerEvaluationDatasetContent) error;
   ValidateSnapshot(*types.CareerEvaluationDatasetSnapshot) error;
   Compute(*types.CareerEvaluationDatasetSnapshot,types.CareerEvaluationObservationContent)
     (*types.CareerEvaluationReport,error);
   EvidenceUnitKey(types.CareerEvaluationEvidence) (string,error).
   Domain never resolves/authorizes source or reads clock/storage; repository must
   rehydrate exact source before passing resolved evidence. A valid DTO/hash/key is
   not authorization. Storage generates IDs/timestamps and canonical content hashes.
10. Full source quote, hash and locators in dataset read are authorized private output;
    response/source_state is not persisted as immutable authority. Dataset history
    source union is checked before any observation/list response. Source mutations
    cannot race the lock-protected import/report commit. Deletion bypasses budget
    and parsing, not identity/member checks. No live capability is enabled.
