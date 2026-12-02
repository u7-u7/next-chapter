# WeKnora Career extension instructions

This checkout extends upstream Tencent/WeKnora; do not replace or rebrand away existing features. Preserve Git history, LICENSE, THIRD_PARTY_NOTICES.md, and upstream module/import identity. Read deeper AGENTS.md for owned paths (notably `cli/AGENTS.md`).

## Scope and truthful status

- Full scope: ten Career modules and all fifteen `/career/*` routes specified in `docs/career/PRD.md`. A route, mock, screenshot or unit-test pass is not a completed product.
- D1 surfaces are explicitly labeled prototypes/foundations. Synthetic previews must be visibly labeled, opt-in and never silently substituted for production data. Never report unavailable API/model/Docker/end-to-end checks as passed.
- Native WeKnora remains functional with OpenViking absent. Resume and JD evidence stays in native RAG; optional OpenViking is for confirmed growth context/task experience/skills only.
- Never fabricate resume qualifications, outcomes, citations, interview evidence, evaluation accuracy, test results or PR status. Match score is not hiring probability.

## Architecture and security

- Reuse Vue 3 / TypeScript / Vite / TDesign, Go Gin handler → service → repository, existing auth/principal model, PostgreSQL/Redis task facilities, native parsers/RAG/Agent/Skills/MCP. Follow `docs/career/API_CONTRACT.md` for D1 fields/routes.
- Every personal row/query/task/cache/index/derived source must bind tenant + authenticated subject. Ignore/reject client owner IDs. Cross-scope reads/writes return indistinguishable not-found; tenant administrators do not gain access to private career records by default.
- Require explicit user confirmation before inferred memory becomes usable; verify deletion from DB, retrieval index and cache, with retryable tombstone/outbox handling.
- Add timeouts, cancellation, retries, idempotency and structured error states for long-running workflows. No paid model calls or secrets in logs/fixtures. Use synthetic test data only.

## D2 private-source boundary

- Read `docs/career/API_CONTRACT_V0_2.md` and `D2_PRIVACY_BOUNDARY.md` for source/version APIs. Current resume/JD staging is dedicated Career PostgreSQL data, not native KB/RAG integration.
- Never copy private Career originals or derived text into ordinary native KB/knowledge/chunk/storage/index/share paths until end-to-end personal ACL is implemented and verified. Same-tenant viewer access and creator ownership are not private-read authorization.
- Read `docs/career/API_CONTRACT_V0_3.md` for private extraction routes and durable attempts. The production native-parser HTTP transport is explicitly configured and unavailable by default; it must not inherit ordinary tenant reader endpoints. A successful synthetic fixture test does not authorize external parsing or prove complete application diagnosis works. Markdown remains untrusted text, not safe HTML or remote-media rendering.
- All personal repositories require a currently active user, tenant and exact membership, not native RBAC-off/admin/home-tenant fallback. Worker claims/completions additionally bind immutable run/source/hash and membership snapshots. Generic task inspectors must neither disclose nor individually mutate private Career tasks.
- Preserve early private cache headers and payload/error/panic log suppression. Keep original bytes and versions immutable; owner-scoped idempotency tombstones must not resurrect deleted sources. Database DELETE is not secure erasure of backups/WAL or already downloaded copies.

## Workflow

- Stable `main`, integration `develop`, changes on `feat/career-*`. No upstream Tencent PRs, unapproved merges, releases or deployments.
- Do not overwrite/rename the existing user's WeKnora contribution fork. Creating a public repository or changing existing remotes needs explicit confirmed target approval. Never force-push or rewrite upstream history.
- Coordinate file ownership before parallel edits. API/schema changes require contract updates; no competing migrations.
- Use existing tests and run final affected type-check/test/build commands. Record passed/failed/not-run precisely and separate baseline failures from new regressions. E2E covers errors, empty/loading states, retries, repeated actions, navigation and user/tenant isolation.
- PRs must be draft unless otherwise requested and include scope, issue reference, actual commands/results, screenshots for UI and known issues. Verify remote commit and exact-SHA CI before claiming upload/CI success.
