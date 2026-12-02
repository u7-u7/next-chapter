> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# Private interview runtime wiring — default OFF

Current evidence: [174 container faults and browser recovery](INTERVIEW174_FAULT_ACCEPTANCE_2026_11_15.md) records real Redis/PG/HTTP and synthetic model behavior, SIGKILL recovery, inflight Redis restart, lost browser responses, current image provenance and limits. `3314da5f` replaces stable broker IDs with fresh UUIDs for the same unclaimed PG run; send authority remains owner-locked PG state. It does not retry consumed delivery or validate real-model quality. The same receipt later adds an actual two-process Claim race under controlled canonical duplicate delivery and a short scheduling pause; natural fairness/scale remain unverified.

## Historical source-only wiring slice

The following pending/source descriptions record the original slice, not current execution status. Refer to the dated receipt above and the acceptance ledger for later checks.

No test/compile was run for this wiring slice. Earlier HTTP/PG pipeline results do
not validate the changed constructors, queue factory, runtime or lifecycle. No real
Redis, paid model, credentials, private resume or remote operation was used.

## Policy and readiness

A new independent `config.Config.CareerInterviewGeneration` maps
`career_interview_generation`; default nil/off and no allowlist cannot send. It does
not inherit composition generation settings. No sample/deployment config is enabled.

`NewCareerInterviewGenerationService` now fails closed without a trusted readiness
callback. Production uses `NewCareerInterviewGenerationServiceWithReadiness` with
runtime.Ready. Synthetic tests explicitly pass a true callback, not a mock production
capability. Capabilities validate membership first; off policy -> disabled; enabled
policy with missing/unhealthy/unstarted/stopped dispatcher -> dispatcher_unavailable.
Issue/unconsumed Confirm cannot select a model or persist new send authority while
unready. Consumed same-key recovery and private history remain independent of Ready.

Runtime's static ModelConfig also reflects constructibility. The service receives
separately normalized raw policy so missing queue is not mislabeled policy-off; actual
permission is always policy AND live readiness. None of these checks bypass the
persisted source/member/intent/head/digest fences in 148.

## One native queue pool, exact health target

Production Redis registration now uses `CareerAsyncQueueBundle`. The legacy exported
`NewAsyncqClient` is unchanged. Bundle uses the exact existing
getAsynqRedisClientOpt options (network/address, DB, TLS, auth, dial/read/write timeouts and pool size), adds `ContextTimeoutEnabled=true`, obtains
one Redis UniversalClient, and creates the single asynq client via
NewClientFromRedisClient. Both queue and context-aware Probe use this SAME object.
No second Redis pool is inferred to be equivalent from environment values.

The queue factory retains fail-fast startup Ping (bounded context); construction
failure closes its pool. Runtime.New itself still has zero network/goroutine side
effects. Bundle.Close owns the shared pool (Asynq does not) and sync.Once prevents
double close. Close marks future probes unavailable. ResourceCleaner registers pool
cleanup first, runtime shutdown later; its documented reverse order drains runtime
before closing the native pool. Stop is bounded and cannot promise remote retraction.

Production provider verifies both a true `*asynq.Client` dynamic TaskEnqueuer and its
pointer equality with bundle.Client before offering the Probe. SyncTaskExecutor is
not registered for this task. Lite mode has no bundle, no valid probe and no enabled
runtime, even if raw policy was mistakenly switched on.

## Async task and privacy

Runtime.Start owns the 15-second probe/reconcile loop; only successful recent probe
can make Ready true. Newly confirmed queued runs are discovered by that loop (up to
one tick latency); HTTP does not call a model or dispatch synchronously. QueueDefault
now recognizes TypeCareerInterviewGeneration. Async mux registers runtime.Handle;
SyncTaskExecutor does not. Generic task inspector already denies all `career:` types.

The new type bypasses generic dead-letter and Langfuse observers. It ALSO bypasses
asynqdl.RecoverMiddleware, which otherwise logs raw panic/stack before any outer
recover can intercept it. A task-specific recovery wrapper ACKs without raw details;
runtime has its own safe recovery. ACK is not business success: PG is authoritative,
and reconciliation cannot re-send a consumed/unknown delivery. Existing composition
and non-private recovery behavior is preserved.

## Original pending verification

Added SOURCE tests cover default-constructor fail closed; ready false hides model
choices and blocks new issuance/confirmation but not consumed recovery; fake Redis
same-pool probes/startup failure/one close; native option equivalence without dialing;
Lite/disabled runtime lifecycle; async registration/private inspector projection;
real middleware ordering with a synthetic secret panic, no observer/log/raw error,
and unchanged non-private panic recovery. Existing PG chain now explicitly opts into
synthetic readiness. None was executed in this slice.

Dependencies already copied into the correct v2 worktree for source coherence:
148 original 7486f5b40/966952378/c48e5dc6b/fe1e6abfe; worker eb81f99a7/b5406df43;
runtime 06497046c. Integrator should use original already-owned commits, not duplicate
cherry-picks from this branch. Only the new wiring commit belongs to this delivery.


### Context deadline correction (source pending execution)

Pinned Asynq v0.26.0 `asynq.go:317` MakeRedisClient does not set
ContextTimeoutEnabled. Pinned go-redis v9.14.1 `redis.go:569` substitutes Background
for connection IO when that flag is false. Merely calling Ping(ctx) was therefore
insufficient. The new explicit option adapter preserves every native mapped field
and adds that flag before constructing the SAME pool used for queue and probe.
A controlled loopback/RESP-handshake-stall test exercises real socket IO with a
150ms context versus 5s read timeout, asserts prompt bounded return and received
request bytes, and closes listener/pool/accepted connection plus joins its fixture.
This test source is not executed yet and no real Redis service is contacted.

### Shared production installation and enabled DI proof (source)

`installTaskObservationMiddleware` is called by the actual RunAsynqServer and the
privacy regression, so tests no longer hand-copy its Use sequence. It installs the
real generic recovering logger behind the private bypass; non-private panic behavior
and both observer positions are checked unchanged.

The trusted CareerAsyncQueue interface is supplied by the actual bundle in production.
Tests build the full same registerCareerInterviewGeneration DI graph, decorate only
the repository with an empty-work synthetic implementation, and supply a same-pointer
native client plus fake healthy probe. They check off, missing bundle, mismatched
native pointer, and enabled-but-not-yet-ready states. Only a started runtime with a
successful probe can reveal allowed model metadata. Shutdown hides it again. Clients
are never dialled, no model inference is called, and this is not live Redis lifecycle
acceptance. The actual independent loopback test above covers IO context timeout.


## 确认丢失与整页恢复

明确确认前，页面保留当前会话和意向编号，参数为 `interview_session` 与
`interview_intent`。刷新时重新按当前登录核对会话，再通过
`GET /api/v1/career/interviews/:session_id/generation-intents/:intent_id/run`
读取已经存在的运行。此路由不接受查询参数，含 `private/no-store`，
返回与普通运行读取一致的状态字段。未确认、错会话、其他账号或来源删除均返回 404。
读取不执行确认或队列派发，链接不记录幂等键、发送披露或回答草稿。
见[实际回执丢失验收](INTERVIEW_RECEIPT_LINK_ACCEPTANCE_2026_11_19.md)。
