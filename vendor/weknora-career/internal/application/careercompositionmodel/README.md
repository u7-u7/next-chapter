# Private composition model adapter (not a product endpoint)

This package turns a previously prepared, explicitly boundary-reviewed composition payload into an actual native model call and validates an ID-only response with `careercompose.Prepared.Parse`. It does not provide tasks, HTTP routes, persistence, review UI or exports. No real provider was called in its tests.

## Required service gates

1. Revalidate active membership, private source ownership, exact source/revision/basis pins and actual complete-block review. Default `careercompose.Prepare` is ineligible; never manufacture a human review from claim confirmation.
2. Show the actual eligible payload and configured provider to the user, minimize it, and obtain a distinct generation/transmission authorization. Boundary review is not sending consent. Arbitrary text may still contain personal information; this adapter is not an automatic PII scrubber.
3. Issue `TrustedPermitForDigest` with the persisted approved configuration digest only in trusted server code with the authenticated scope, exact `Prepared` and approved model snapshot. Its fields cannot be filled by request JSON. It binds payload/model hashes, expires after five minutes, and allows one attempted send across copies. An uncertain error needs a new explicit action, not automatic replay.
4. Pass an explicit enabled configuration and allowed model ID. Zero configuration yields `model_unavailable`, not synthetic output.
5. Before persisting any result, revalidate source lifecycle, membership/pins and apply CAS/idempotency. This adapter does not perform those repository checks.

## Native reuse and privacy

`GetModelByID` verifies active, KnowledgeQA, same-tenant, remote status. The returned model is deep-copied and compared to the permit's exact model fingerprint. Native `chat.NewRemoteChatResolved` is built from the same once-resolved, hashed snapshot, avoiding `GetChatModel`'s second mutable-row lookup and hidden tenant cloud credential fallback. Signed/AppID/AppSecret providers are unavailable here. The factory override is package-private for tests only.

Supported transport is the four audited **text-only** remote protocols. Ollama, image/local-file resolution, tools, generic Agent/MCP memory, and other model families are not supported. Only two text messages are constructed from domain-filtered complete blocks and confirmed JD requirements. Embedded instructions remain untrusted data; the model cannot return accepted free-text changes. Provider format settings are hints, not trusted schema validation.

A private context suppresses model request/usage/debug/Langfuse/stream-packet payload observation. No raw provider error is returned or stored by this adapter. Returned errors are fixed codes. Only a normal `stop`, zero tool calls and valid domain output succeed; truncation, malformed JSON and invalid IDs fail. Model-call timeout is bounded to at most 60 seconds (default 30). Parent cancellation propagates. No network retries or stripped-image fallbacks are permitted for marked calls.

The context marker is not global tracing isolation: future Career handlers/tasks must retain their own no-store, redacted error/panic, source ACL and task-inspector boundaries. Provider retention and provider-side billing are outside this protection. Runtime model revocation after the validated snapshot is not transactional; the durable worker checks current source/member/send fences during transport and cancels local work on revocation; this cannot retract already delivered provider data.

## Local evidence

`go test ./internal/application/careercompositionmodel ./internal/infrastructure/careercompose` exercises configuration/permission denial, same-scope model checks, invalid/duplicate JSON, truncation/tool rejection, timeout/cancellation, single-send/expiry, deep-copy configuration and rejected cloud fallback. An in-memory HTTP RoundTripper drives the actual OpenAI-completions client, verifying text on the wire, private context, no tools, safe error codes, no retry and no source/error logs. Native four-protocol tests live under `internal/models/api`.

This is a tested adapter foundation, not end-to-end product acceptance, real-provider compatibility certification, factual verification, or permission to transmit any real user's material.
