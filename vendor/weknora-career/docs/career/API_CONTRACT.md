> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# Career API contract — v0.1 / D1 foundation

**Contract frozen for D1 parallel implementation on 2026-10-29.** This is an implementation contract, not a statement that the endpoints are complete. See `STATUS.md` for actual verification. Additive changes require updating the contract and both clients/tests. All future endpoints below remain planned until verified.

## 原件保留策略增量（174）

[API v0.13](API_CONTRACT_V0_13.md)约束默认关闭的原件/JD长期级联同意、CAS停用、后台清理及恢复边界；不覆盖独立资产。

## 后续私有记忆上下文与删除影响索引（155）

本页是D1基础合同，不以其扁平列表/删除envelope覆盖后续模块。
[MEMORY_CONTEXT_CONTRACT_V1](MEMORY_CONTEXT_CONTRACT_V1.md) 是新增接口与数据结构
的权威入口；MEMORY_CONTEXT_UI_HANDOFF（参见公开验证说明） 记录前端
分范围验证，实际后端终态另见集成状态。默认模型OFF，路由存在不等于可发送。

- 既有 `POST /interviews/:session_id/generation-intents` 添加可选
  `selected_memories:[{memory_id,expected_revision}]`（最多5条；仅question/followup）。
  服务端重建所有正文/历史并返回V1完整不可变`disclosure`；客户端不能选协议、
  填模型来源hash或声称历史为空。review不取得新记忆授权。
- `GET /interviews/:session_id/generation-history?limit=20&offset=0` 使用
  `{success:true,data:{items,total,limit,offset}}`，items是run/tombstone判别联合。
  墓碑只保安全标识、终态与投递风险，不通过旧run DTO恢复擦除私文。
- `POST /deletion-impact-previews`：`{target:{kind,id,expected_revision,operation}}`；
  `GET /deletion-impact-previews/:preview_id` 只读原冻结预览，不延长过期时间。
- `POST /deletion-impact-previews/:preview_id/apply`：
  `{expected_digest,explicit_cascade_consent:true,idempotency_key}`。只有本次明确
  级联同意可执行；目标/图由服务端冻结，客户端不传自制影响项。结果
  `{success:true,data:{deleted:true,database_state:"db_absence_verified",external_delivery_state:"not_recalled"}}`
  不证明外部模型忘记、缓存或备份已清理。
- 旧root delete/reject有额外已发布记忆依赖时409
  `requires_explicit_cascade_consent`；过期/图变化409需重新预览与同意，未知Apply
  不自动换键。10000 receipt配额拒新Apply但不阻原成功键恢复；超限管理员擦除
  流程尚未实现。V1 tokenizer特殊标记可能使输入fail closed，不能静默改披露字节。

## 后续个人偏好与模型请求预算（160）

[PERSONAL_PREFERENCES_AND_BUDGET](PERSONAL_PREFERENCES_AND_BUDGET.md) 定义
`GET/PUT /api/v1/career/preferences` 的完整字段、CAS、默认关闭与 UTC 日请求计数。
编排、面试和路线在实际发送事务内共用个人额度；设置保存不等于单次发送同意，
取消/超时/来源删除不能退还可能已发送的额度。密钥安全输入、自动保留清理、
token/货币成本仍待实现，不能把本增量当成完整设置模块验收。

## Shared rules

个人模型密钥的 161 增量见 [PRIVATE_MODEL_CREDENTIALS](PRIVATE_MODEL_CREDENTIALS.md)：
`GET /api/v1/career/model-credentials` 与 `PUT /:model_id`，严格 owner/CAS、加密保存、
只返回状态；凭据修订进入三条发送流程的冻结授权和在途复核。密钥保存不是模型调用
或资料发送同意，也不自动替用户撤销供应商旧密钥。

- Prefix: `/api/v1/career`; JSON snake_case; RFC3339 UTC timestamps; UUID resource IDs; dates `YYYY-MM-DD`.
- Success: `{ "success": true, "data": T }`; list: `{ "success": true, "data": T[], "total": number }`. Delete: `{ "success": true }`.
- Fail using existing `internal/errors.AppError` / `middleware.ErrorHandler`, not an incompatible error envelope. Existing codes: validation 1010, unauthorized 1001, forbidden 1002, not found 1003, conflict 1005, unavailable 1008, timeout 1009. Field details must not echo secrets or document text.
- Scope derives only from authenticated request context: positive `types.TenantIDFromContext` + `types.PrincipalFromContext`, currently **web_user only**. Persist principal `StorageID()` as `subject_id`. Reject missing scope; never accept tenant/owner/subject from body/query/path. A different tenant or user sees the same 404 as an absent resource. API-key / IM / embed support is **not enabled in D1**.
- Routes are registered after native Auth and API-key gate. D1 personal career endpoints are not declared as API-key-capable. Reuse native viewer RBAC for workspace membership, with personal ownership checks in service/repository independent of optional RBAC rollout.
- Reject malformed/unknown JSON properties; cap request size (64 KiB for profile/goals). Trim strings; Unicode character limits, not byte limits. No raw SQL filters/order from client.
- Client identity intent is separately fenced: account<local-test-path> transitions invalidate Career drafts and pending reads; no old mutation may be replayed after native token refresh into another scope. Check the final transport headers, not only pre-click state. JWT decoding in the client is only change detection, never authorization; the server remains authoritative. Same-scope token rotation is allowed.
- Explicit optimistic concurrency: profile writes use `expected_revision`; goal updates/deletes use `expected_revision`. Revision starts at 1, increments only on committed changes. Stale revision = 409; not silent last-write-wins. `expected_revision=0` creates a missing profile only.
- No model call is required for any D1 endpoint. No in-memory persistence or generated demo data in production API. Unavailable DB/provider returns an error, never a synthetic success.

## D1 exact endpoints

### GET `/capabilities`

```json
{"success":true,"data":{"api_version":"v0.1","stage":"prototype","native_context":true,"openviking_context":false,"modules":[{"id":"profile","route":"/career/profile","status":"foundation","reason":"Profile and goals are initial persistence foundations; resume evidence integration is planned."}]}}
```

`modules` must contain all 15 route IDs below; `status` is `foundation | planned | available | unavailable`. D1 profile/dashboard may be foundation; all unfinished workflow modules are planned. `available` requires acceptance evidence, not just a route or unit test. `native_context` reports selected architectural default, not verified RAG end-to-end readiness; no implication that a model is configured. This endpoint must not claim OpenViking enabled without an actual healthy implementation.

Route IDs: `dashboard`, `profile`, `resumes`, `resume-analysis`, `resume-editor`, `jobs`, `match`, `interview`, `roadmap`, `progress`, `applications`, `knowledge`, `memory`, `evaluation`, `settings`.

### GET `/profile`

Returns `{success:true,data:null}` if no profile exists, otherwise `Profile`. A missing profile is an empty state, not an error.

```ts
type Profile = {
  id: string; display_name: string; education_level: string;
  graduation_year: number | null; city: string; experience_summary: string;
  skills: string[]; preferred_locations: string[];
  revision: number; created_at: string; updated_at: string;
};
type ProfileWrite = {
  expected_revision: number; display_name: string; education_level: string;
  graduation_year: number | null; city: string; experience_summary: string;
  skills: string[]; preferred_locations: string[];
};
```

### PUT `/profile`

Body `ProfileWrite`; returns persisted `Profile` (200). `display_name` max 80, `education_level` max 40 (free text, no guessed credential), `city` max 80, `experience_summary` max 4000 characters; skills at most 50 x 80; locations at most 20 x 80; graduation year null or 1950–2100. These are self-reported values, not verified evidence. Empty optional text/arrays is permitted. A missing profile + expected_revision > 0 or existing profile + mismatched revision returns 409.

### GET `/goals?limit=50&offset=0`

Returns scoped goals ordered by `created_at DESC, id DESC`. `limit` default 50, range 1–100; `offset` non-negative, maximum 10000. Invalid paging is 400. `total` counts the same scoped dataset.

```ts
type Goal = {
  id: string; title: string; target_role: string; target_date: string | null;
  priority: 'high' | 'medium' | 'low'; status: 'active' | 'paused' | 'completed';
  notes: string; revision: number; created_at: string; updated_at: string;
};
type GoalCreate = {
  title: string; target_role: string; target_date: string | null;
  priority: 'high' | 'medium' | 'low'; status: 'active' | 'paused' | 'completed'; notes: string;
};
type GoalUpdate = GoalCreate & { expected_revision: number };
```

### POST `/goals`

Body `GoalCreate`; returns persisted `Goal` (201). Title required, 1–120 trimmed characters; target_role required, 1–120; notes max 4000; valid calendar date or null. All enum fields required. Multiple active goals are allowed; never silently replace another goal.

### PUT `/goals/:id`

Full replacement body `GoalUpdate`; return persisted `Goal` (200); absent/cross-scope = 404; stale revision = 409. Update is atomic on scope+id+revision.

### DELETE `/goals/:id?expected_revision=N`

Required positive revision. Return `{success:true}` (200); absent/cross-scope = 404; stale revision = 409. UI confirms before removing. Delete is atomic on scope+id+revision. Future linked workflow resources require explicit archive/cascade policy; D1 has no linked resources.

### GET `/dashboard`

```ts
type Dashboard = {
  profile_exists: boolean; goal_count: number; active_goal_count: number;
  resume_count: number | null; application_count: number | null;
  completed_interview_count: number | null; learning_checkin_count: number | null;
};
```

D1 originally returned only profile/goals counts. The current aggregate extension is specified in [Dashboard and read-only capability status](DASHBOARD_SETTINGS_CONTRACT.md): migrated private workflow data supplies resume, application, ended simulated-interview and unrevoked self-reported check-in counts. An unavailable optional schema remains **null**, distinct from a real zero. A DB failure must render error/retry, not masquerade as empty data. Success 200.

## D2–D7 planned resources (not implemented by this contract)

- Resumes: `/resumes`, `/resumes/:id/versions`, `/resumes/:id/analysis`, `/resumes/:id/exports`; native upload and parser provenance, strict per-owner source access. Immutable source versions.
- Jobs: `/jobs`, `/jobs/:id/requirements`; `/matches` joins an explicit resume_version and job_version, returns weighted components, coverage/gaps and evidence, never hiring probability.
- Editor: `/resume-suggestions`, explicit accept/reject, optimistic version writes, revision diff/export; no invented facts.
- Interview: `/interviews`, `/interviews/:id/turns`, `/interviews/:id/review`; technical/project/behavior/HR rubric and evidence, session history.
- Learning: `/roadmaps`, task dependency DAG, 30-day schedule, `/checkins`, progress aggregates; edit/regenerate preserves completed work.
- Applications: `/applications`, stage transitions, linked interview/offer/todos, list and Kanban share one persisted source.
- Knowledge: native KB/knowledge/chunk retrieval services; store source IDs and positions, not a parallel opaque vector store.
- Growth memory: native memory manager + Career source links, confirmed-only recall; optional OpenViking context adapter, source/delete/index/cache verification.
- Evaluation: `/evaluation/datasets`, `/evaluation/runs`, retrieval recall@k/MRR/nDCG, evidence support/citation location checks, p50/p95 latency and cost metadata. LLM rubric scores are subjective judgments, not objective accuracy.
- Tasks: `/tasks/:id`, `/tasks/:id/cancel`, `/tasks/:id/retry`; persisted state, timeout/cancel/retry and execution logs. UI never displays a queued task as completed.

## Typed agent/run schema direction

ResumeAgent, JDAgent, InterviewAgent, RoadmapAgent each have explicit versioned input/output JSON schemas, allowlisted tools, structured error (`code`, `retryable`, `safe_message`, `field_errors`), and run ID. Every output claim references source evidence or is marked a user question/suggestion. Run states: `queued → running → succeeded | failed | cancelled | timed_out`; retries create a new attempt with parent ID and idempotency key, not resurrection of a terminal attempt. Persist tenant+subject on enqueue and re-check scope/source authorization in the worker. Logs store IDs, timings and redacted diagnostics, not raw resume text, prompts, tokens or credentials.

## Controlled roadmap proposal increment

See [ROADMAP_GENERATION_CONTRACT.md](ROADMAP_GENERATION_CONTRACT.md) for the dedicated, default-off roadmap generation endpoints. This bounded implementation uses durable single-send consent with a synchronous native call, not the generic queued-agent schema direction above. Unknown delivery is explicit and confirmation recovery never retransmits. Proposals remain separate from the existing user-confirmed roadmap save operation.
