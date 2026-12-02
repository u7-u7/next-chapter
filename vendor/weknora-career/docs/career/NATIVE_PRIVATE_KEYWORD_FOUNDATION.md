> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# Private native keyword retrieval foundation — intentionally unavailable

This is NOT a completed ContextProvider or native RAG integration. Native vector,
hybrid, embedding, Agent, ordinary KB/files and OpenViking are not implemented here.
No runtime/container/ordinary RetrieveEngineRepository registration is added.
No provider Index/Save/Move or index publication operation exists; migration 149's
WithAuthorizedSources callback authorizes private keyword SEARCH only.

## 149 → 150 boundary

149 binds an immutable original source/version/extraction to personal policy. Only
its owner/member/source-locked short transaction can supply authorized views. Views
are not transferable tokens and this provider has no public SearchAuthorized API.
Search requires exact selected policy/generation set and authenticated owner; it
uses the callback transaction's context/deadline, not the outer unbounded context.
Post-callback repository validation and successful transaction return precede any
result return. Driver/parser errors become fixed safe codes, never original text.

150 creates a new fixed career_private schema and source_chunks base table only.
It refuses to adopt an existing namespace; it does not change search_path, install
extensions or create a fake BM25 index. Metadata values are bound, never identifiers.
Composite FK to binding(policy_id,generation,tenant_id,subject_id) cascades deletion;
no UPDATE CASCADE can relabel old text with a new generation. PUBLIC has no schema,
table or sequence privileges. A future publication operation needs separate exact
source/lease/hash fencing and explicit authority; this table is not such an API.
Down takes exclusive lock and refuses nonempty chunks. DROP SCHEMA RESTRICT rejects
unrelated added objects; migration execution must remain transactional so any
failure restores the entire prior state. This is online PG row deletion, NOT
proof of external index/cache purge, backup/WAL erasure or physical secure deletion.
149 purge intent remains pending; do not acknowledge external purge from 150 cascade.

## Real capability checks, mandatory unavailable gate

Inspect is default disabled. Explicit opt-in only permits catalog reads:
pg_search extension, native compatible score(anyelement)->float4, extension-owned
||| operator, fixed private schema/table and a valid/ready/live BM25 index.
Missing/error returns unavailable. No ILIKE or synthetic retrieval fallback exists.
Even if ALL these objects exist, Inspect still returns
owner_statistics_isolation_unverified and Available=false. There is no ready=true
path in this slice. Shared BM25 corpus statistics can affect rankings across owners;
SQL owner/source filtering and hiding numerical scores do not solve that side channel.
A supported, tested owner-isolated native index strategy must be designed before
removing this gate. No speculative partial-index/partition DDL is supplied.

Consequently this implementation currently does NOT send user queries to native
search SQL, does NOT index private text, and does NOT claim real search quality.
The dormant query/hydration functions are source scaffolding, not an available
backend. SQL shape tests are not evidence that pg_search accepts these operators or
that rank/statistics isolation is correct. Current environment has no pg_search or
vector extension; no install/network/model call is requested.

## Native reuse / dormant pipeline

The ordinary native KeywordsRetrieve keeps exactly the same SQL and behavior.
Only its fixed content-||| predicate and whitelisted score-select construction are
extracted into shared helpers, preserving original public tests. The private path
never calls the ordinary entrypoint, which logs query text. It uses the same native
score detection compatibility (paradedb.score or pgsearch.score) and token operator
with schema-qualified, extension-owned operator resolution.

If a later validated release opens the statistics gate, candidates must join live
policy+binding, exact owner, selected source IDs/generations/hashes BEFORE ORDER BY
and LIMIT. No client table/namespace/search_path/source-view authority is accepted.
Hydration recomputes exact UTF-8 text hash, compares source provenance/version, owner,
generation, original codepoint ranges and chunk hash/quote; any invalid candidate
rejects the whole result. Future logs/server audit/extension diagnostics and model
exposure must be validated before that release. Current GORM sessions discard SQL
logging; raw driver errors and private query/source are never application logged.

## Source verification plan/status

Authored only; gofmt/diffcheck, no compilation or tests run in this worktree.
- Existing native SQL-shape regression plus shared-helper exact SQL test.
- Synthetic catalog mocks: no extension => only catalog read, no query/index writes;
  even mocked global BM25 => mandatory unavailable (NOT a mock success claim).
- Internal query-shape bound values/owner-before-limit and codepoint/hash hydration.
- Real-PG test source: 149→150, namespace preexistence preservation, unsupported
  Inspect/Search with zero chunk writes and no query/source log, composite-owner FK,
  nonempty down refusal, source deletion cascade, RESTRICT rollback on extra object.
Synthetic fixture insertion only tests FK storage; it is not an index publication.
No actual BM25/vector/Redis/provider/Agent or external purge acceptance is claimed.

## UTF8 prerequisite and first validation failure

The first focused run failed the Chinese/emoji char_length constraint because its
verifier initialized PostgreSQL with SQL_ASCII (initdb --no-locale without -E UTF8).
That failure remains evidence, not a successful business test. Migration 150 now
refuses non-UTF8 databases before creating any namespace; Inspect also fails closed
on non-UTF8. The PG test explicitly requires server_encoding=UTF8 and retains exact
Chinese/emoji codepoint assertions. A fresh UTF8 verifier is required; no assertion
was weakened to byte counts or ASCII-only fixtures. Extra source tests cover all
catalog objects present yet Search still unavailable, explicit policy revocation
and tenant cascade with 150 present. Online FK cleanup is not external purge proof.


## 2026-11-04 后续原生存储验证

实际 pg_search 0.25.11 已验证共享 owner 过滤会改变另一用户的排名，独立物理索引
保持稳定。157 新增独立用户语料和持久物理清理存储，详见
[存储/探针范围](NATIVE_PRIVATE_CORPUS_STORAGE.md)。完整元数据过滤索引使用精确
哈希约束的 TEXT（原生不支持 BPCHAR），并核实真实 operator 位于 pg_catalog。
这些结果没有开放本文件的旧 provider；应用发布、当前授权检索、执行器、向量/混合、
问答与 Agent 仍按完整计划继续。不能只修改 unavailable 布尔值宣称接通。
