# Native learning-plan proposal adapter

This package is a controlled native text-model transport, not a fake provider,
roadmap repository, consent store or automated learning assessment.

- `Select` freezes the same native provider/model configuration used for actual
  transport. Its digest binds credentials and resolved routing without exposing
  them in public disclosure.
- `Messages` is the complete fixed system/user message list shown for consent.
  `Format` remains nil, so the native client cannot append an undisclosed schema
  suffix. Inputs whose special-token neutralization would alter the disclosed
  bytes fail closed. All source text and learning notes are untrusted data.
- `TrustedPermit` is callable only by trusted orchestration after durable
  send-once consumption. Its mandatory fence must revalidate the exact persisted
  run, identity/membership, source/current roadmap pins and cancellation state.
  A copied permit shares a single-use atomic flag. The adapter checks the fence
  before and after transport and polls it during transport; revocation cancels
  locally but cannot retract remote delivery. No provider retry is attempted.
- Output is a proposal only. JSON is strict, the whole DAG and schedule must pass
  existing roadmap domain validation, the target/date/capacity header is fixed,
  and any current task referenced by a checkin (even revoked/progress-only) is
  immutable in a generated proposal. References and resource title/URL pairs may
  only reuse the existing plan's allowlists. Resources remain unverified.
- A human must review/edit and explicitly save via the normal roadmap CAS API.
  Shape/reference constraints cannot establish semantic truth, educational value,
  skill mastery or provider quality. Stages are expressed in task descriptions
  and dependencies; no separate phase schema or resource discovery is claimed.

Tests use synthetic data, doubles and the actual native HTTP client with a
controlled in-memory transport. They do not call a paid provider or prove live
model quality.
