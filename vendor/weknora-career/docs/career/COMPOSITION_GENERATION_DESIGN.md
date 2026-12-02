> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# Private composition generation — next lifecycle contract (not implemented)

This design follows the existing private extraction queue/lease boundaries, but model delivery has stricter non-replay semantics. The current composition baseline/boundary APIs never call a provider. The native generator adapter is disabled by default and is not a durable task service.

## Authorization and immutable request

An explicit authenticated generation action must show provider/model identity and the exact selected text (including any manually supplied claims). It binds composition ID and boundary revision, both immutable structure/source pins, current membership/user revision, a model configuration fingerprint, eligible-payload fingerprint, consent timestamp, deadline and idempotency key. Boundary review is not sending consent. Model-generated relevance must not change match scores or confirmed qualifications.

No caller-controlled owner, source hashes, endpoint, credentials, raw prompt or fabricated successful proposal is accepted. Model configuration remains trusted server configuration and must use the audited supported remote text-only path. Missing server enablement/allowlist returns unavailable. No cloud credential fallback, tools, multimodal, private ordinary-KB indexing or paid development calls.

## Attempt lifecycle and uncertainty

1. Create a persisted queued run and owner-scoped idempotency receipt in one PostgreSQL transaction. Queue payload contains only opaque run ID; ordinary task inspectors cannot disclose or mutate private runs.
2. A worker atomically checks current owner/membership, exact pinned boundary/source lifecycle, deadline and model fingerprint, then claims a fenced lease. A stale or duplicate worker cannot send.
3. Before transport, atomically consume a durable send authorization. The in-process one-use `Permit` is defense in depth, not a substitute for this persisted fence.
4. A run whose send authorization has been consumed must never be automatically delivered again after worker loss, queue replay or timeout. The network boundary cannot prove exactly-once vendor execution. Unknown outcomes are explicitly terminal/uncertain, not silently retried or called successful.
5. Cancellation and deletion invalidate the fence. Completion rechecks exact run/lease/pins/current authorization and cannot resurrect deleted or cancelled work. A late provider response is discarded.
6. An explicit retry creates a new attempt and new informed send authorization; the UI explains possible prior vendor execution/cost when outcome was uncertain. An idempotent HTTP replay of the original create returns the original run, not another send.
7. Queue dispatch retries are allowed only while durable send authorization remains unconsumed. No automatic retry of an actual or possibly delivered provider call.

## Stored result

Only a strict parsed ID-only proposal may be retained, referencing the exact successful generation run and boundary revision with owner-bound foreign keys. Provider errors, credentials, raw requests/responses and reasoning are not persisted. Error codes are allowlisted safe enums. A successful controlled fixture response proves transport/schema behavior, not live model quality.

Per-block acceptance is a separate authenticated CAS operation. It requires the successful proposal identity and exact boundary revision, renders immutable server-side original text, and records decisions/history. Editing boundaries invalidates applicability of older proposals. Approved document versions and downloads remain another explicit gate; locked/rejected/proposed source material must never be silently exported as verified facts.

## Required tests before enabling

Real PostgreSQL worker races and duplicate delivery; current membership revocation; source/composition deletion; cancellation during model request; expired lease/late completion; model/payload changes; original HTTP retry vs deliberate new attempt; crash before and after durable send consumption; unknown vendor result; foreign successful-proposal reference; generic task inspection; payload logging/tracing suppression; and real API/UI explicit send disclosure. Use synthetic data and controlled transport only during development. Live quality/browser/Docker/Redis acceptance is separately reported.
