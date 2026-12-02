> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# Interview generation private HTTP boundary

Status: source implementation only. No compile, tests, database integration, browser
or real-model acceptance has run for this slice. Production default config is disabled;
Initial HTTP slice registered only repository/service/handler. The subsequent
source-only runtime wiring is described in INTERVIEW_RUNTIME_WIRING.md and remains
default-off; no live Redis/model or enabled deployment acceptance is claimed.
Composition's enable flag does not enable interviews.

All routes below use `/api/v1/career`, private web scope and current active membership.
API keys (including full-access keys) are rejected. Early CareerPrivacy middleware
suppresses private payload/error logging and sets no-store; handlers repeat headers.
Canonical nonzero lowercase UUIDs are required for paths and idempotency keys.
Model IDs are opaque bounded server-allowlisted IDs, not assumed UUIDs.

| Method / route | Input | Success data |
|---|---|---|
| GET `/interview-generation-capabilities` | no query | capabilities below |
| POST `/interviews/:session_id/generation-intents` | `{expected_revision,operation,model_id}` | 201 IntentView |
| GET `/interview-generation-intents/:intent_id` | no query | 200 IntentView |
| POST `/interview-generation-intents/:intent_id/confirm` | `{approve_confirmed:true,idempotency_key}` | 202 RunRecord |
| GET `/interview-generations/:run_id` | no query | 200 RunRecord |
| GET `/interview-generations/:run_id/output` | no query | 200 GenerationOutput |
| POST `/interview-generations/:run_id/cancel` | strict `{}` | 200 RunRecord |
| GET `/interviews/:session_id/generations` | optional limit 1..100, offset 0..10000 | 200 RunRecord array + total |

JSON envelopes are `{success:true,data}`; list additionally has `total`.
No unknown/duplicate/null body keys or unknown/duplicate query values are accepted.
Operation is question/followup/review. Client owner/parent/payload/provider/config/
digests are never trusted or bound. Trusted storage commands are assembled server-side.

Capabilities: `{available:boolean,reason:string,models:[{id,provider,model_name,destination}]}`.
Disabled yields false/`disabled`/[]; enabled with no eligible models yields
`no_available_models`. Only configured allowlisted models that pass native current
private scope and safe-recipient validation appear; no secrets or internal digest.

IntentView is defined in career_interview_generation_storage.go. `model_input` is the
full user-derived input selected and rebuilt server-side, not a fake anonymization.
Fixed system and output-format instructions are additional. Display everything as
inert text. `delivery_warning` means prior execution/charges may have occurred.
An intent preview does not send. Confirmation must be an explicit action using the
same intent and stable key. Unknown response never permits automatic new intent/key.
Queued is not sent; cancellation cannot guarantee remote withdrawal or refund.

Current model/protocol digests are mandatory for UNCONSUMED intent confirmation.
For an already-consumed intent, service bypasses current model selection and passes
empty current digests ONLY to storage's same-key receipt recovery. Storage must still
verify intent/key/owner/member/source and may deny deleted/revoked history. This
supports original-run recovery after configuration disable without authorizing sends.
Read intent/run/history/output and cancellation remain available when disabled, under
the same scope/source checks. 148 read methods do not reconcile or requeue jobs.

Errors: existing private Career envelope, 401/403 identity, 404 foreign/missing,
409 CAS/source/config/head conflict, 422 malformed/capacity, 503 disabled/unavailable
with `details.reason=interview_generation_unavailable`. Internal digests/lease/owner
fields are excluded by run DTO JSON tags. Output is separately domain-validated;
never return raw provider text. Model review remains subjective, not objective skill
or qualification verification.

## Dependencies and verification receipt

Requires storage contract 675ad85b6 and adapter 7ac4f423d, plus actual 148 repository
implementation providing NewCareerInterviewGenerationRepository and consumed receipt
recovery accepting empty current digests. Contract alone is not a runnable repository.
Synthetic service/handler/router/DI test sources are included; they have NOT run.
Formatting: `<local-test-path>`; static `git diff --check` only.
Parent owns exclusive serial compile/test resources and full PostgreSQL verification.

## Worktree handoff / preserved mistaken branch

Correct workspace: weknora-career-interview-generation-http, branch
feat/career-interview-generation-http-v2, base ba4a71b49. Dependency copies are
9c8abcfc9 (675ad85b6) and 1ea5504ef (7ac4f423d); do not cherry-pick duplicated deps.
An earlier worktree-add failed because weknora-career-interview-http already existed;
a shell without set-e then incorrectly added dependency commits 69426b882/41f44c807
to that old feat/career-interview-http tree, whose prior HEAD was 5bc335308. Parent
explicitly instructed preserving those commits (no reset/revert). Original tree was
clean; no existing source overwritten. All subsequent write commands in the correct
v2 tree use set-e and assert exact branch first. Only new HTTP commit is for integration.

## Native-to-HTTP integration test source (pending)

`exerciseInterviewGenerationHTTP` hooks existing `exerciseMatchHTTP`, hence uses
real native PDF/DOCX parsing fixtures, persisted private source/structure snapshots,
146 session and 148 intent/run stores. It never inserts question rows by SQL.
Explicit synthetic test config enables one allowlisted model ONLY in test; production
DI remains OFF. An in-memory `api.HTTPClient` RoundTripper checks private marker,
exact origin/path and complete disclosed payload followed by fixed JSON schema;
it cannot forward network calls. The global is restored with t.Cleanup; no t.Parallel.

Sequence: HTTP session -> server intent -> explicit confirm -> real trusted worker
with context.Background -> actual native adapter -> fenced PostgreSQL question append
-> HTTP answer -> followup -> answer/end -> evidence-bearing subjective review.
It checks consumed original-key recovery through a separately disabled service,
cross-owner denials, unknown-delivery one-send/no replay and sticky fresh disclosure,
and post-source-delete output/history/receipt denial. The returned deletion closure
runs after the existing real private document deletion; it does not mutate fixture
questions or pretend completed answers are model-quality evidence.

Requires actual 148 implementation/migration plus careerinterviewworker
(eb81f99a7 + b5406df43 or integrated equivalent) alongside HTTP commit. These are
not copied into this worktree and therefore integration cannot compile standalone.
Real PostgreSQL/native-parser fixture tooling is inherited from the main router suite;
no browser/JWT/Redis/live vendor or objective AI-quality acceptance is claimed.
Source is gofmt/diff-check only until parent runs its exclusive test window.
