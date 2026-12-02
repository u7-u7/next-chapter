# Private interview native adapter — source implementation, not enabled product

No HTTP endpoint, runtime registration, worker, repository writes or default enable.
Uses the interview domain and shared frozen snapshot, not composition permits.

## Required trusted worker sequence

1. Preview exact Prepared.ModelInput with personal resume/JD text and transcript.
   Not anonymous. Only static system/schema instructions are excluded, no user data.
2. Persist random intent UUID, source/member/session pins and expected hashes.
3. Explicit consent creates one independent run. Worker obtains random lease UUID
   and must succeed at durable ConsumeSend exactly once before constructing Permit.
4. TrustedPermit is internal only, NOT proof of persisted consent. Scope, modelID,
   Prepared identity and binding must match. Zero values cannot send.
5. Mandatory ContinueSend callback immediately before Chat must revalidate complete
   binding, consumed-send state, lease, session-global head/slot, member and source.
6. Worker must poll that fence during transport and cancel context on revoke/delete.
   Adapter checks cancellation after response; worker rechecks on fenced completion.
   Cancellation cannot retract data already delivered. No automatic replay.

Binding fields mirror migration-148 contract: IntentID, RunID, SessionID,
SessionRevision, ExpectedNextSequence, Operation, PayloadDigest, ModelDigest,
ProtocolDigest, LeaseToken, DeadlineAt. IDs and lease are canonical nonzero UUIDs.
Scope/ModelID are also bound privately. Copied permits share one atomic send flag;
that in-process flag does NOT replace durable send fencing.

PayloadDigest: SHA256(json.Marshal(Prepared.ModelInput)), lowercase hex. Includes
mode/op/revision/sequence/exact source IDs/text/transcript/rubric. Repo independently
verifies immutable source pins. ModelDigest: persisted shared frozen fingerprint,
never replaced by a later newly resolved configuration.
ProtocolDigest: PromptDigest(mode,operation), SHA256 JSON in field declaration order:
Version, WireVersion, System, UserPrefix, Schema. WireVersion is currently
native-text-nonstream-schema-v1. Changes to prompt/schema/assembly require version
bump and new explicit consent. Four mode prompts and three operation prompts.

Question/review results are domain-validated. Reviews are model_subjective, never
objective accuracy or hiring odds. Four dimensions; scores require answer evidence,
otherwise insufficient_evidence/null/empty evidence. All skipped means no scores.
Strict structural evidence validation does not establish model semantic quality.

Private lookup/send markers suppress native payload logs. Frozen transport keeps
SSRF and private redirect rejection, exact protocol/auth snapshot binding. No tools,
images, streaming, retries, GetChatModel fallback or raw errors. No real calls.

## Verification status

Only source, synthetic test source, gofmt and diff check authored. No compilation
or tests run here; parent owns serial window. Tests cover prompt/payload binding,
zero/replaced permits, failed fences/deadline/model change, one-send copies,
invalid output, all-skipped review, native intercepted transport exact messages
including static schema suffix, ABA, and private logs. No socket is dialed.

WireVersion is an explicit maintenance contract, NOT automatic source hashing.
Any native request serialization or fixed schema suffix change must bump it and
require new consent. Default natural-language output is Simplified Chinese;
quoted evidence stays verbatim in its original language.
