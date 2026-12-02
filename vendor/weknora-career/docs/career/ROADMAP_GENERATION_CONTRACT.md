# Controlled learning-roadmap proposals

This increment adds native model proposals to the existing private, user-confirmed
30-day roadmap. It does not replace the manual editor, progress history, or
revision checks. A generated proposal is not a saved plan or evidence of mastery.

## Boundary

Generation starts from a saved current roadmap revision: either an existing task
plan or an explicit **goal draft** with no tasks yet. The server
rebuilds the confirmed goal, current task plan, selected evidence references and
self-reported progress. It resolves selected matching requirements and interview
review dimensions within the authenticated tenant **and** subject. A referenced
assessment is not independently verified skill deficiency. User/source text is
untrusted data, not instructions to the model.

Before transmission, an expiring intent discloses the exact final messages and
native model/provider/destination. Confirmation is separate from saving a plan.
Changes in source revisions, roadmap revision, membership or model configuration
invalidate the old authorization. Generation uses the existing native frozen
model snapshot and private-call transport, not a mock/fallback model or a new
provider credential surface.

## HTTP surface

All paths below are under `/api/v1/career`, private and non-cacheable:

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/roadmap-generation-capabilities` | Read safe availability/model choices |
| POST | `/roadmaps/:roadmap_id/generation-intents` | Issue exact disclosure for `expected_revision`, `model_id` and optional `adjustment_task_ids` |
| GET | `/roadmap-generation-intents/:intent_id` | Recover the same intent and consumed run binding |
| POST | `/roadmap-generation-intents/:intent_id/confirm` | Explicit `approve_confirmed` with stable `idempotency_key` |
| GET | `/roadmap-generations/:run_id` | Recover durable state |
| GET | `/roadmap-generations/:run_id/output` | Read a validated proposal, never automatically save |
| POST | `/roadmap-generations/:run_id/cancel` | Cancel locally; cannot retract a provider request |

Owner identifiers, source text, replacement prompts and provider destinations are
not caller-writable fields. Cross-scope access remains indistinguishable from
not-found; tenant administrator status does not authorize personal records.

### Selected-task adjustments

Omitting `adjustment_task_ids` preserves the original full-plan protocol and bytes.
If present, the array must contain 1–100 unique canonical nonzero task UUIDs from
the saved current snapshot. Null, an empty array, unknown IDs and tasks referenced
by any checkin are rejected, including progress-only and revoked history. An empty
initial goal draft cannot request a task subset.

The selection is stored in the existing immutable Input JSON and included in the
full final-message disclosure. Intent, run and output echo the original selection;
confirmation, continued authorization and completion reconstruct the same scope.
The separate protocol is `career-roadmap-task-subset-final-messages-v1`.
This does not reduce transmission to selected tasks: the complete plan, evidence
and self-reported progress remain disclosed as context for dependencies/capacity.

The model returns a complete plan with the same number of tasks and the same task
ID at every array position. Every unselected task must be entirely unchanged.
Only selected existing tasks may be edited; adding, removing or reordering tasks
is rejected. The original goal/window/header, DAG, daily capacity, known resource/
source references and checkin protections still apply. New tasks can be added only
through the existing explicit manual editor or a separate full-plan proposal.

The UI freezes selection with its preview and unchecked send confirmation, verifies
matching scope on original-request recovery and output, and refuses unselected
changes. Loading a proposal remains a separate action into an editable local draft;
persisting it requires the existing explicit revision-checked save. No new database
or model authority is created by a scope field or a read-only recovery.

### Initial goal draft

Existing `POST /roadmaps` accepts optional `generation_seed` alongside the usual
confirmed goal, timezone, window start, daily capacity, `explicit_confirm` and
idempotency key. The seed is exactly `{source_refs: [...], resources: [...]}`:
1–5 unique selected matching-requirement/interview-review references and 0–5
unique unverified HTTPS resources. No caller evidence text, owner or inferred
progress is accepted. These are source pointers; the server resolves their
private text again before disclosing a model request.

`tasks: []` is valid only with a valid seed. This state is a goal draft, not a
task plan or completed learning. It has no check-ins, revocations or progress,
and cannot be checked in or rescheduled. Creation makes no model request. Seed
sources must be current and remain permanently linked to the roadmap; deletion
uses the existing source cascade. Seed is immutable on subsequent edits. A task
plan cannot be reduced back to zero tasks.

The normal generation intent/confirm/output endpoints handle initial proposals;
no new endpoint, table or database is needed. Initial and seeded-adjustment
protocol variants require the identical `generation_seed` in output. Legacy
manual plans omit the field entirely and keep their prior message protocol and
receipt fingerprint. Clients must preserve the seed during explicit adoption.

## Delivery and recovery

This is a bounded **synchronous** native call after durable single-send
consumption, not a Redis job. Repeating confirmation recovers the same run; it
must never send again. A crash, timeout or cancellation after consumption can
leave delivery uncertain. Unknown delivery is not a failed-but-safe-to-retry
promise. A new attempt requires a new disclosure and explicit approval. Request
cancellation cannot erase a payload already received by a model provider.

## Proposal and save

The output must satisfy the existing DAG, dependency, 30-day calendar and daily
time-budget validators. Goal and scheduling header remain pinned. Tasks linked
to recorded check-ins remain unchanged in generated proposals; progress events
are server-owned and are never accepted from model output. Only selected source
references and existing or seed-selected resource URLs are allowed. Every seed
reference must be used by at least one proposed task. Initial proposals must
contain at least one task. The 30-day window does not require a task every day;
empty dates remain rest or independent practice, not implicit completion.
URLs are **not verified or
fetched**; this feature does not invent citations or validate resource quality.

The user explicitly loads a successful proposal into an editable draft, reviews
it and confirms saving with the existing roadmap PUT/expected revision contract.
No automatic overwrite, automatic check-in, inferred mastery or automatic memory
publication occurs. Regeneration uses the newly saved current revision and its
current self-reported progress. Original plan history remains immutable.

The UI separately offers saving a goal draft, exact final disclosure, model
authorization, loading a proposal and confirming the edited plan. Saving the
goal, viewing a proposal or checking in never substitutes for another action.

## Deployment and validation limits

`career_roadmap_generation` is a separate trusted server configuration and is off
by default. It requires an explicit allowlist of existing native model IDs. The
request timeout defaults to 30 seconds; invalid settings fail closed. Enabling
interview or resume generation does not enable this operation.

Goal drafts extend persisted snapshot JSON without a schema migration. Upgrade
all API processes reading the same database together before creating one; old
binaries reject zero-task snapshots or drop the seed. A binary rollback requires
first reviewing/exporting or deleting these new records with the supporting API,
including their immutable history; changing only the current revision cannot
make old history compatible. Existing manual records stay compatible.

Synthetic provider tests demonstrate contract handling only. They do not prove
real provider quality, resource correctness, browser/JWT acceptance, production
throughput, or the complete personalized learning product.

### Durable identity and limits

An intent and its possible run share one opaque record ID. The cancel endpoint
accepts that ID while confirmation is in flight, including before consumption;
a cancellation racing ahead of confirmation prevents sending. A consumed run's
cancellation may stop local work but does not establish remote erasure. Recovery
of a terminal intent may redact `messages` while retaining its run binding.

Persisted states are `awaiting_consent`, `running`, `succeeded`, `failed`,
`cancelled`, and `unknown`; the run API exposes only consumed runs. Generation is
bounded to 50 records per roadmap, 100 retained records per owner, 1,000 permanent
confirmation receipts per owner, two active sends per owner and eight sends per
process. Deleting a roadmap cascades its private generation context; confirmation
receipt tombstones survive to prevent deleted request-key resurrection. These are
storage/dispatch safeguards, not a complete tenant billing or rate-limit system.

Changing model-provider settings does not recover a failed transmission. A new
intent and approval is required for another send; reading an old consumed receipt
works even after the deployment configuration is disabled.

Deletion impact previews enumerate roadmap generation records, disclosure/output
counts and possible prior delivery. Their approval digest binds send status,
consumption/deadline and payload/model/protocol hashes. Issuing or consuming a
new intent after preview invalidates that preview; users must review a fresh
impact. The transaction explicitly verifies generation rows are absent after
cascade rather than inferring this solely from a missing roadmap root.
