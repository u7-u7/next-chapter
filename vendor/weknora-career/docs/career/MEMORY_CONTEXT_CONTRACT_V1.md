> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# Memory context + deletion impact V1 freeze

Based on main `d968fc14c` and the reviewed lineage proposal through `a591afb68`. Contract/types only; no migration/runtime enabled and no tests run here. Migration155 reserved by lead. Existing defaults OFF and no paid/real model or remote publication authorization change.

## Ownership and additive types

Types owner: `career_memory_context.go`, additive HTTP `selected_memories`, trusted Issue selection, optional Input.MemoryContext and IntentView.Disclosure. The nil optional fields preserve legacy no-context JSON bytes; new memory-aware requests use `career-interview-memory-context/v1`, not silently upgraded old intents. Existing interfaces retain signatures to avoid breaking all mocks. GORM marker/155 record structs are storage owner's files; new public history is an independent interface, not raw erased ledger projection.

- Graph/storage worker owns155, graph builders, memory links/disclosure/preview/receipt records, scoped deletion helpers and old repository deletion gates. No service/handler/router changes.
- Runtime worker owns interview domain/model wire/Prepare, existing generation service/repository/worker changes, exact disclosure persistence calls and history read policy. Coordinate existing generation repository files with storage helpers; do not both edit the same file.
- HTTP/UI owner later implements separate deletion service/handler/DI/routes and safe history endpoint, then UI preview/consent; no claim of backend implementation from these types.

## Exact APIs

All under `/api/v1/career`, private web + current member/owner, API keys denied, early no-store/nosniff, strict duplicate/unknown/null JSON rejection; canonical nonzero UUID and bounded positive revisions. No user-supplied owner, raw source, digest on Issue, or model protocol config.

1. Existing `POST /interviews/:session_id/generation-intents`: prior required fields unchanged; optional `selected_memories` omitted or `[]` = no new selection; explicitnull rejected. Each `{memory_id,expected_revision}` required, no duplicates, ≤5, actual memory confirmed/source validity rehydrated. Only question/followup accept nonempty selection. A review cannot acquire new memory authority. Empty selected does NOT omit historical lineage.
2. Existing intent GET returns optional `disclosure: CareerInterviewDisclosureSnapshot` for V1; immutable actual Issue contents, full selected context + historical labels + actual final system/user message contents including output-format instructions. Credentials/transport headers never exposed. `model_input` remains for compatibility and must equal disclosure.ModelInput. Each related memory true deletion clears the full private snapshot, not merely its digest. Old no-memory protocol stays on its old serialized path.
3. `GET /interviews/:session_id/generation-history?limit=20&offset=0`: new safe paginated `{success:true,data:{items,total,limit,offset}}`. Each item is discriminator `kind=run` with ordinary LIVE run metadata OR `kind=tombstone` with **only** dedicated ID/status/reason/context-deleted/delivery-risk summary. Exactly one pointer. No ordinary erased run DTO. Existing `/generations` list compatibility path must omit erased rows with live-only total until clients switch; it cannot serialize erased fields. Both are scoped and source-authorized; pagination never means all history.
4. `POST /deletion-impact-previews` body `{target:{kind,id,expected_revision,operation}}` →201 `{success:true,data:CareerDeletionImpactPreview}`. Allowed kind resume/job/match/roadmap/memory/interview; operation delete, except memory also reject. Reject retains existing pending-only precondition. This records a preview but deletes nothing and never queues/models. Items include owner-only affected IDs/revisions/created_at/action, counts, no text; explain entire sessions include early questions not using memory.
5. `GET /deletion-impact-previews/:preview_id` →200 same; reauthorize owner/member, never extend expiry or replace frozen graph. Owner switch clears UI content. No arbitrary query/body.
6. `POST /deletion-impact-previews/:preview_id/apply` body `{expected_digest,explicit_cascade_consent:true,idempotency_key}` →200 `{success:true,data:{deleted:true,database_state:"db_absence_verified",external_delivery_state:"not_recalled"}}`. Server preview holds target/op/CAS; apply cannot choose a different operation/target or client count. Original reject cannot become delete. No private details in saved deletion receipt. DB state proves only declared inspected private objects, not backups/remote model forgetting.

Preview default TTL5min, max20 active/owner, max1MiB JSON and4096 impact items; graph≤256 roots/1024 edges/depth16. Whole operation rejects if bound exceeded, never partial/truncated safe graph. Counts distinguish pending intents, pending/unknown runs, published sessions/messages/outputs, downstream memories/roadmaps, private disclosure snapshots. Unknown delivery shown even without local published dependency; no invented local transcript. Preview graph digest binds server target/op/revision, sorted complete impacted graph and pins, current membership epoch, each relevant run state/send-consumed/slotepoch/risk, and count/action sets. Preview metadata includingexpiry is server-owned; apply checks expiry independently.

Owner locked apply: first check samekey receipt (request fp binds previewID+expectedDigest+explicitconsent), then validate preview/live target and full currentgraph digest. Existing successful original key returns original opaque result even after preview expiry/root deletion; different params samekey409. No receipt means expired preview409, changed graph/revision/membership409, no mutation. Rebuild graph before first delete and verify declared private rows absent afterwards. Receipt cap10000; successful replay is checked before new quota. Preview cannot be reused to erase newly created dependencies; source/Complete serialization under same owner lock invalidates old preview if new output appeared.

## Existing deletion ingress inventory (source evidence)

| Existing HTTP | Repository gate before any write | Why |
|---|---|---|
| DELETE /resumes/:id; DELETE /jobs/:id | `career_documents.go` Delete, inside owner tx after identity/currentrevision and **before first blob/version delete** | version→structure→session, and match/roadmap/memory historical source cascades |
| DELETE /matches/:match_id | `career_match.go` Delete before root delete | match snapshot→151/152 links→consumed memory→other sessions |
| DELETE /roadmaps/:roadmap_id | `career_roadmap.go` Delete after oldkey recovery/currentCAS before delete | snapshot→memory→published sessions; historical union remains relevant |
| POST /memories/:memory_id/reject; DELETE /memories/:memory_id | `career_memory.go` erase for op reject/delete after existingreceipt/CAS/status before root delete | edited pending can still have old consumed confirmed snapshot; reject is real deletion |
| DELETE /interviews/:session_id | `career_interview_storage.go` Delete before root delete | output→151/152→other sessions; explicit original session deletion alone does not authorize newly indirect sessions |

`routes_career_structure.go` has create/read/review/revisions but NO structure DELETE; no current public single source-version/output deletion route. Their removal via root/DB FK must be included in graph and triggers, not silently exempted. Internal deletion of expired *unconsumed*148intents is not source deletion and must not cascade sessions. New deletion ingress must use the same gate before becoming callable.

`career_composition.go Delete`, `career.go DeleteGoal`, application Delete/DeleteItem, evaluation Delete/DeleteObservation are existing user deletes but are NOT source targets for152 (source refs exactly match/interview/roadmap). Current graph has no reverse edge from these leaves into memory: preserve their legacy behavior. Tenant/user teardown and raw database operations are administration paths, not authorized by this UI API;155 deployment must separately audit FK cleanup/trigger behavior and cannot claim interactive consent for administrative erasure.

Old Delete with no NEW published-memory dependent session retains existing result/key semantics; pending-context runs can be scrubbed to safe bones, not misclassified as new session deletion. With at least one additional published dependency outside the pre155 authorized root cascade, old route returns409 reason `requires_explicit_cascade_consent` **before any private deletion**. Conservative preview may be requested regardless; it must never downgrade existing root expectedrevision/status rules. This gate must be in repositories, not only UI or HTTP.

## Shared repository helper contracts (same package; no nested transaction)

Storage owner provides these functions in NEW files; runtime/legacy repositories call them with already-held canonical owner lock and member authorization:

```
careerDeletionGraph(tx *gorm.DB, scope types.CareerScope, target types.CareerDeletionTarget)
    (*types.CareerDeletionImpactPreview, error) // unpersisted graph data; server assigns ID/times/digest
careerRequireLegacyDeletionConsent(tx *gorm.DB, scope types.CareerScope, target types.CareerDeletionTarget) error
careerInterviewMemoryContext(tx *gorm.DB, scope types.CareerScope, sessionID string,
    selected []types.CareerInterviewMemorySelection) (*types.CareerInterviewMemoryContext, error)
careerCheckPublishedMemoryCycle(tx *gorm.DB, scope types.CareerScope, sessionID string,
    selected []types.CareerInterviewMemorySelection) error
```

Names/signatures are frozen collaboration contracts, not exported API/implementations. Graph helper never deletes. Legacy gate does not recurse into Apply or open another transaction; Apply uses its verified plan to perform the same lower-level scoped delete+absence checks without bypassing original target CAS. Runtime calls current context helper at Issue/Confirm/Claim/Consume/Continue/Complete; cycle check again in Complete immediately before atomic lineage+146message/148output publication. Late cycle detection discards private output and retains send-risk bone; no resend.

155 storage records and private snapshot insert/read/erase helper signatures still belong to storage/runtime coordinated implementation. They must retain a single owner transaction, not expose external ContextProvider or authorize send from a DTO. Domain validator receives server-built MemoryContext and maintains question source/evidence rules. Full serialized input/disclosure ≤1MiB; historical items≤256; owner full immutable disclosure bytes≤100MiB with quota checked before newIssue, never evict private history to make room. Samekey historical replay before new-capacity checks.

## Erasure/recovery/public errors

155 context_erased_at marker is checked **before digest comparison**. Zero64hex sentinel only erased, live strong valid nonzero hash; one-way DB guard prevents resurrecting/refilling. Keep run/intent/FK/slothead/epoch/attempt/stickyunknown; no nullable hash alternate or head reset. Pending/no output deletion cannot delete unrelated oldsession; published output deletion requires preview/apply consent. Full source/selected/historical/wire snapshots are true-delete cleaned; current labels never replace frozen historical snapshot.

401 auth missing;403 present unauthorized scope/API key;404 foreign/unknown owner alwaysgeneric. Only after owner/current-member verifies a tombstone may Get/oldkey restore return404 reason `context_deleted`. 409 reasons: `requires_explicit_cascade_consent`, `deletion_preview_stale`, `memory_context_changed`, `memory_dependency_cycle`; legacy CAS/keyconflict stays safegeneric409.422 shape/limits (`memory_context_limit`);503 runtime disabled/unavailable fixedsafe. Map errors to existing envelope with safe `details.reason`, never wrap raw memory/provider output. Public errorstrings do not substitute actual owner checks.

Newselection strictly currentconfirmed; historical memory editedpending/sourcechanged/revoked can be labeled history and freshly disclosed, not newfacts. Source trueDelete/ownerloss harddeny. Consumed oldkey read uses fixed immutable Issue snapshot and original historicalresult with separate currentlabels, not new-send digest equality. It cannot invoke Select/Prepare/send or resurrect erasedcontent. Full HTTP/native/PG/browser implementation and verification remain pending.


## Review final freezes

- Preview storage: Create may purge already-expired private preview content inside the same owner-locked transaction. In addition to20 active previews, hard caps are1000 retained records and20MiB owner preview bytes. Never silently evict active previews; refuse new creation with the explicit quota error when limits remain exceeded after permitted expired cleanup. GET of purged/unknown preview returns404; an existing expired preview cannot Apply. Successful Apply receipts are independent opaque records, looked up before preview existence/expiry/newquota checks, so the original successful key remains idempotent after preview cleanup. Cleanup never deletes these receipts to make capacity.
-155 DOWN is fail-closed against **every155-dependent persisted object**, not just nonempty memory links: erased intent/run skeletons, zero-digest sentinels, V1-protocol intents/runs, immutable disclosure snapshots, published lineage, intent/run source refs, previews and155 receipts all block downgrade. Preflight and DDL stay in one locking transaction. No removal of tombstones, reset of slot/epoch, rewriting protocol or erasing private records to pass downgrade. Old binaries cannot safely interpret erased markers or V1 payloads even if all source links were cleaned.
- Existing frozen intents retain their original protocol and bytes. For each NEW Issue, the server must first resolve both explicit selection and actual published history: nonempty selection **or** nonempty published historical lineage requires V1. Omitted/empty selected_memories cannot bypass historical disclosure. Only when both are empty may MemoryContext remain nil and use the byte-compatible legacy path. Client input cannot choose protocol or claim that server history is empty.

### Native V1 final-wire implementation boundary

V1 assembles and stores both final system and user message contents, including
exactly one fixed JSON-schema instruction. Native `Format` is nil for V1: no
provider JSON-mode guarantee is claimed. Output is still strictly locally parsed;
invalid output is not retried automatically. The legacy nil-context wire and
protocol digest remain unchanged. Only V1's fixed system prompt whitespace is
canonicalized before hashing and disclosure; private input text is not trimmed.

The existing native tokenizer-control neutralizer remains enabled. If it would
change any final disclosed message bytes (for example a literal `[INST]` in an
otherwise valid memory), V1 rejects the preview/generation before transport with
`invalid_input`. This deliberately restricts some legitimate text rather than
silently modifying private source content or bypassing native safety. A future
explicitly disclosed normalization protocol is required to support such cases.
Controlled real-native request tests cover all four supported API protocols;
these test sources are not a claim of live-model or production validation.

Compatibility correction: the native Anthropic wrapper returns `end_turn` for a
normal complete response, whereas other wrappers return `stop`. The interview
adapter accepts these two complete codes only, with zero tool calls and strict
output validation. This corrects legacy nil-context Anthropic response handling;
it does not change legacy nil-context request JSON or protocol-digest bytes.

## 2026-11-06 可选独立召回来源

168对selected_memories增加可选recall:{query_id,projection_id}，正文仍由服务端重建；最终Selected/Historical增加可选授权审计元数据。旧nil/manual字节和协议不变，召回使用独立wire指纹。查询有效期只限制新选择，最终模型许可仍单独同意且在消费时核验投影grant。详见[召回到面试契约](INTERVIEW_RECALL_CONTEXT.md)和实际验收，不能由客户端正文/期限替代权限。
