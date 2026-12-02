> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# v0.6 design — AI-targeted resume composition and explicit review

Status: design for the next local implementation, not an available model feature. No paid model calls or private-data transmission are performed by this development task. Full resume rewriting/diff/export scope remains in the PRD; the first safe model operation below is targeted composition, not a claim that free paraphrasing preserves facts.

## Trust and model boundary

Reuse an explicitly selected active, same-tenant native chat model only after a trusted Career-private context suppresses request/response logging, debug dumps and secondary tracing exports throughout its actual provider path. No native tenant reader/model fallback, hidden default model, tool execution, external URL retrieval or stored credentials are introduced. Missing/unapproved configuration returns unavailable. The UI identifies the selected provider and asks for the explicit generate action before any future runtime request; changing source or provider is not silent retry consent.

Resume and JD text are untrusted input. Use only explicitly human-confirmed complete movable blocks in the exact pinned resume review. A structure group may be only one bullet, not a complete employer/project context: claim confirmation alone never makes it movable. Boundary review must pin both source structures and partition the original groups contiguously, without overlap or omission. Each block explicitly marks whether it is movable; fixed blocks stay untouched and are not model-selected. All members of movable blocks must be confirmed. Exclude recognized contact/identity fields and unrelated profile data. Current literal structure kinds do not classify all personal details: unclassified text may still contain personal information, so no claim of automatic anonymization is made. The eventual UI must display the exact text to be sent and obtain a distinct explicit generation action/provider disclosure; confirming a block boundary is not transmission authorization. Preserve group-local company, role, date, negation, qualifiers and original member order. A confirmed manual claim remains user-supplied, not source-literal or verified truth. Model linking to a JD requirement is a relevance suggestion, never permission to update a match score, mark supported capability or infer a skill gap.

## First typed model output

The model returns only a bounded JSON object with a permutation of server-issued eligible group IDs and optional per-group confirmed JD requirement IDs. Every eligible group appears exactly once; no omission, duplication, foreign ID, free title, rewritten value, quote or free-form explanation is allowed. The server renders all text from pinned immutable review/source data and attaches provenance itself. Fixed nonfactual presentation advice may use an allowlist (for example `check_punctuation` or `consistent_bullets`); it is kept separate from document content and is not automatically applied.

This is explicitly named **AI 针对性编排建议**. Only explicitly reviewed complete blocks can reduce the risk of moving an achievement to another employer; preserving individual generated groups is insufficient. Review remains human semantic confirmation, not automated fact verification. Free rewriting and selective omission remain separate unimplemented capabilities requiring whole-context diff and explicit fact review; they are not simulated by this endpoint.

## Persistence and lifecycle acceptance

An optimization draft pins resume/job structured revisions, immutable source identities and model configuration identity (never credentials). A persistent generation attempt has queued/running/succeeded/failed/cancelled states, delivery intent, lease/deadline and fencing, current-member authorization, safe error codes, explicit retry with a new attempt, cancellation and source-deletion races. A late response cannot resurrect or change cancelled/deleted work. No arbitrary raw model prompt/response/error body is retained in logs or public task inspectors. Only validated ID-based suggestions persist.

Each proposed group move is separately pending/accepted/rejected with before/after context; acceptance uses version CAS and deterministic conflict-free composition. Reject preserves the original placement; pending suggestions are not silently exported. A new source review requires an explicit rebase/reconfirmation, never automatic evidence rebinding. Immutable approved document versions preserve whole groups and source/manual provenance. Export uses only an owned saved approved version, treats all content as text, and shares the same live membership/no-store/deletion policy. Database removal does not claim to erase previously downloaded exports/backups.

## Required proof before claiming availability

- Controlled provider transport produces real native chat requests without live vendor calls; no source text in INFO/debug/tracing/error channels, with non-Career behavior preserved.
- Strict server decoding rejects extra fields, unsupported schemas, invented/repeated IDs, oversized output, model prompt injection and partial JSON; no LLM repair request or synthetic success fallback.
- Real PostgreSQL attempts, CAS, idempotency, source revocation/deletion and late responses; restart/queue failure remain distinct from generation success.
- UI provider disclosure, explicit generate, wait/cancel/retry, per-move accept/reject and exact before/after context; no unaccepted suggestion in export.
- Real generated DOCX/PDF export round-trip readability, links/images not fetched, private download and immutable version binding.
- Live-model quality, full browser/JWT, Docker and native private RAG remain separate gates. A fixture pass never proves model quality or full resume optimization.

## Frozen source, proposal and decision records for implementation

Initial source basis uses the v0.5 `CareerMatchBasis` shape (exact resume/job structure IDs/revisions and their document/version/hash basis). The composition record stores source bindings, a revision, selected validated proposal ID and explicit group decisions, not a copy of raw model prompts. Model generation is a distinct attempt, not a composition revision overwritten in place.

The pure domain API defaults to unavailable without an explicit complete-block boundary review pinned to both structures; it prepares only explicitly movable blocks, parses only `{group_order: string[], requirement_links: [{group_id: string, requirement_ids: string[]}]}`, and rejects duplicate JSON keys as well as unknown fields/invalid Unicode. Every group-order ID must be an eligible group exactly once; requirement links only reference confirmed JD requirements and contain no free explanation. Model-generated relevance stays unconfirmed metadata.

The preview uses original complete-block slots (the ID-only wire field remains named group_order). Pending/rejected/noneligible groups stay at their original positions; only accepted groups may exchange their own slots according to the proposed order. Each decision carries `pending|accepted|rejected`. The UI explains that accepting only one group can have no visible movement and shows the actual whole-document before/after preview before saving. Group internal values, member order and provenance never change. No hard-coded accuracy percentage or fictional optimized text is inserted.

Suggested bounded private API (not available until implementation and tests):

- `POST /resume-compositions` with exact resume/job structure IDs and revisions plus idempotency key creates a baseline draft, without invoking a model.
- `GET /resume-compositions`, `GET /resume-compositions/:id`, `GET /resume-compositions/:id/revisions`: personal records and immutable decision history, with source-current-vs-pinned notice.
- `POST /resume-compositions/:id/generations` with expected revision, explicit model ID and idempotency key requests a durable proposal attempt. Model/provider identity must be disclosed before this explicit action.
- `GET /composition-generations/:id`, `POST /composition-generations/:id/cancel`, a new explicitly confirmed generation intent with `parent_run_id` (no direct retry endpoint): private status and fenced lifecycle. Retry creates a new attempt, never rewrites a terminal result.
- `PUT /resume-compositions/:id` with expected revision, proposal ID and complete group decisions saves a validated preview/history revision. No source text, owner, score, quote, rendered document or arbitrary provider URL is accepted from the client.
- `DELETE /resume-compositions/:id?expected_revision=N`: CAS deletion plus minimal receipt tombstone; no recreation on stale retry.
- A separately confirmed saved document version and private PDF/DOCX export will be added after lifecycle acceptance. A JSON preview is not a completed export feature.

Next migration slot is 000140, owned by the composition persistence worker only after implementation assignment. Exact typed interfaces and bounds must be finalized before parallel HTTP/storage/UI changes; the route list alone is not a frozen Go DTO or an authorization to enable a live provider.
