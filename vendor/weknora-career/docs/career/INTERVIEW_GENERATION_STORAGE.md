> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# Private interview generation storage — migration 148 (source-only, not validated)

No runtime/model/HTTP enabled by this module. Migration 147 belongs to composition safety repair, not this module.

## Trusted contract
`CareerInterviewGenerationRepository` issues server random UUID intents (also consent nonce). Public confirm supplies intent + explicit approved true + UUID-derived request hash only. Current model/protocol digests are service-derived, never user input. Model ID, provider/model/destination display are trusted sanitized configuration; no credentials/full Model object or private source text are persisted in intent/run.
`PayloadDigest = hex SHA256(json.Marshal(Prepared.ModelInput()))`. ProtocolDigest binds exact system/user prompt, schema and wire assembler version through the independent interview adapter, never composition Permit/schema. Same exact digest must be checked before dispatch; no silently upgraded prompt.
Preview `model_input` is complete actual selected raw extraction/JD and immutable transcript (not corrected claims), fixed source/member/version; no summary. `delivery_warning` covers ANY unresolved prior send, not just previous_run_id. Five-minute intent TTL, unconsumed expiry reclaim, owner caps1000 intents/2000 runs/10000 tombstone receipts.

## Session-global sequencing
One owner/session slot with epoch/head; every confirm CAS compares issued epoch/head/warning, atomically creates run + opaque receipt + consumes intent + advances slot. No standalone CreateRun/public AppendQuestion. Competing presigned intents stale after one confirm. All worker phases validate head/epoch as well.
PreviousRunID always links global predecessor. ParentRunID only links same operation/revision/next sequence retry. Attempt increments across ANY unsuccessful predecessor even changed operation/revision; max5 consecutive unsuccessful attempts. Only legitimate new step after success resets1; same successful operation/revision/sequence cannot be regenerated. Successful review on same ended revision is final for this rubric.
Unknown, consumed cancellation/timeout/failure set sticky UnresolvedDelivery; later success does NOT prove earlier unknown was not executed. Every later fresh disclosure still warns. No automatic resend, even for pre-send timeout (new consent required). Queue deadline5m, running lease30s.

## History vs send authority
Consumed samekey recovery reconstructs immutable transcript prefix preceding frozen expected sequence, not current revision. It still validates current owner/member/source and original membership snapshot. No enqueue/send on replay. Unconsumed confirm and all worker send/completion require exact current session revision/nextseq/status, fixed source pins and payload. Session End/Cancel invalidates in-flight authority; already-consumed outcomes become unknown, never claimed unsent.
All writes lock owner then session/slot. Question completion strictly parses against rebuilt domain Prepared then atomically appends assistant message and advances session revision/sequence. Review completion requires ended complete pairs and exact answer evidence then stores immutable private output. Raw model response never persisted. No fake generated question fixture in production.
Source/session deletion cascades slots/intents/runs/outputs and wipes receipt targets, leaves opaque owner/request-key tombstone only. No rawsource or original résumé/JD deletion from run/session cleanup. Down migration locks/refuses any nonempty generation history or tombstones, never silently drops consent.

## UI/read contract (not routes)
Intent fields fixed in types. Run detail metadata plus separate Output(runID) returns run/session/revision/messageID and exactly one question/review typed domain output. Review subjective rubric only, not objective correctness/hiring odds. Public DTO should never expose lease/digest/member. 403/404 must clear private view. Pending unknown request key remains for recovery; no automatic fresh confirm.

## Verification
Not compiled or run. Real PostgreSQL concurrency/cascade/timeout and synthetic parser tests required before integration claims.

### Source implementation ledger
- `675ad85b6`: frozen types/interfaces/contract.
- `7486f5b40`: migration148, repository+worker methods, initial8 PostgreSQL test functions. Not compiled/tested (parent exclusive Go window).
- Additional source assertions: sticky warning survives retry success and next step, max5 unsuccessful attempts, concurrent ConsumeSend exactly one winner, active-membership version change invalidation.
- Complete boolean is true only for successful validated output persistence. Safe failure terminalization may return false,nil; caller must not label it succeeded or assume no terminal write.
- Complete before send accepts only safe codes model_unavailable/configuration_changed/invalid_input/cancelled. After send any transport failure becomes unknown. Invalid output is failed with delivery flag+sticky warning, no output/message appended.
- Consumed samekey confirm can omit current model/protocol digests; it only recovers an authorized historical run and never sends. New consume still requires both current trusted digests. No false dummy hash needed while runtime disabled.
- Worker methods reject caller-bearing contexts; owner is derived from persistent locked record. Their context is not an HTTP principal context.
- Source-only gofmt and git diff --check completed. No PostgreSQL migration, compilation, provider call, remote write or UI verification performed by this worker.

### Independent review correction: prospective transcript capacity
Reviewer identified that legal question text could make the newly persisted full escaped transcript exceed1MiB, breaking subsequent session reads. Completion now checks the exact prospective session/messages/sources with the same `interviewPayloadSize` guard as Answer before inserting any message or advancing revision. Rejection becomes `failed/output_too_large`, retains consumed-send marker and sticky warning, and leaves session readable/unchanged. Synthetic PG source constructs19 completed pairs with HTML-escaped characters, fits the existing payload just under limit, and verifies a legal2000-rune next question is not persisted. This regression is source-only, not yet executed.

### Consumed intent key classification
After receipt miss, consumed intent rejects conflict before checking current-config digests. Samekey historical recovery can omit digests; differentkey on consumed intent is conflict; unconsumed empty digests remain invalid. This avoids dummy hashes and preserves disabled-runtime history. Added PostgreSQL source regression; this narrow change not run by this worker. Parent separately reported preceding c48 revision realPG generation12 + interview11 and2package vet passed; that is not verification of this newer patch.
