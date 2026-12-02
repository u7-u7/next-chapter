> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# Private generation consent HTTP slice

Status: local handlers/services are registered in the runtime behind disabled-by-default trusted configuration; runtime validation is pending. Default trusted configuration is disabled. This is not a live model, browser or complete optimizer acceptance.

## Exact disclosure and explicit consent

All paths below are relative to /api/v1/career. GET /generation-capabilities returns only safe, currently selectable server-allowlisted model metadata; disabled returns available:false and models:[].

- `POST /resume-compositions/:composition_id/generation-intents`: `{expected_revision, model_id, parent_run_id?}` creates a five-minute server-issued intent. Only an enabled server allowlist model is selectable. The model must have an explicit recipient URL without credentials, query or fragment; public disclosure shows its origin, effective provider/model and exact selected `ModelInput` JSON. The response does not expose model credentials, digests, membership snapshots or internal prompts.
- `GET /generation-intents/:intent_id`: returns the same immutable selection after current private source/member checks. The selected JSON is actual data supplied alongside fixed system instructions, not an anonymization guarantee. It may include personal information; the UI must render untrusted text safely and require a distinct explicit sending action.
- `POST /generation-intents/:intent_id/confirm`: `{approved:true,idempotency_key}`. The service reloads the server-selected model using private-log suppression and supplies a fresh effective configuration fingerprint to atomic repository confirmation. Client owner IDs, model/payload/config hashes, prompts and proposals are never accepted.
- Confirmation creates a **queued** durable run only. It does not call a model or enqueue inline. The enabled reconciler may queue unconsumed runs; provider delivery is never implicitly retried. A repeated confirmation uses the same key and returns the original run under repository invariants, not a second call.
- Retry requires a **new intent** with `parent_run_id`; disclosure includes `prior_delivery_may_have_occurred`. Prior unknown/cancelled outcomes may already have executed or incurred cost. Merely reopening a preview is not permission to retry.
- `GET /composition-generations/:run_id` retrieves private status. `POST /composition-generations/:run_id/cancel` accepts `{}` and fences local results. It cannot promise remote cancellation or reversal of prior cost.

All handlers set no-store and reject duplicate, unknown, null required fields and oversized bodies. They use the existing Career strict JSON/error boundary. Errors are safe enums: invalid422, conflict/capacity409, foreign404, unauthorized401/403, disabled/config unavailable503; no raw model/DB errors are echoed.

## Effective configuration identity

`careercompositionmodel.SnapshotDigest` binds a deep-copied full model row plus native resolved provider/auth/protocol/recipient/remote model/spec and protocol settings. Only the hash persists. This corrects the prior row-only fingerprint, which did not change when provider catalog defaults changed. Permit, generator, intent service and durable worker must use this same helper. The generator rechecks after client construction before consuming its in-process permit. No runtime model lookup falls back to hidden tenant/cloud credentials.

## Tests and unverified scope

Tests use synthetic records and controlled doubles only; no provider network call is made. Parent integration verifies the real PostgreSQL intent and native protocol flow separately. Runtime/container validation, sending UI, live provider quality, signed JWT/browser, Docker and real Redis remain separate gates. Handlers existing in source do not make these endpoints available in a deployed product.

### Frozen native transport boundary

The generator now resolves the native catalog once per construction, validates
that resolution, hashes it, and passes that identical snapshot to
`chat.NewRemoteChatResolved`. It does not reread the catalog inside the factory
or rely on before/after equality, so a catalog A → B → A reload cannot silently
select B's wire protocol. Native endpoint authentication and SSRF checks remain
in force. Model headers/extra/spec originate from a JSON-deep-copied model row;
resolved vendor/settings originate from the native runtime's cloned definition.
The fingerprint also binds deployment default credentials and vendor headers
(hash only, never public). Existing intents with the previous fingerprint will
fail closed and require a new disclosure. Career refuses providers with dynamic
endpoint callbacks because their recipient cannot be represented faithfully by
the current origin-only preview. Other native callers retain their behavior.

Controlled tests cover an actual native completions request under a catalog
A → B → A change, including protocol path, model, default authentication and
vendor headers; HTTP is intercepted in memory. A separate constructor check
covers retained SSRF rejection. These new tests are pending the parent's serial
integrated run; no live provider call or full product acceptance is claimed.

Production workers must construct permits with `TrustedPermitForDigest` using
the persisted consent fingerprint. The helper never resolves a replacement
fingerprint. `TrustedPermit` remains only a convenience for controlled/internal
callers that have just verified consent; it must not replace persisted consent
in the asynchronous worker. A regression covers configuration mutation between
stored-hash verification and permit construction, requiring zero model calls.

The disclosure's `exact_payload` is the entire user-derived `ModelInput` JSON,
not an abridged preview. It excludes only fixed application system instructions
and the native client's fixed output-format/schema instruction. The HTTP → PG →
worker integration asserts the complete native message list: exact system text,
roles, fixed data prefix, exact disclosed payload, and exact appended schema.
It does not weaken equality to substring matching or omit any user-derived data.
This correction is pending serial execution; earlier failure identified the
native format suffix, not a difference in the disclosed personal data.
