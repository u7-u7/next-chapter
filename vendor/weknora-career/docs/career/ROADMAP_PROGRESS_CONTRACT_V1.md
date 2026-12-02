> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# Roadmap / Progress v1 frozen implementation contract

Status: approved design direction, implementation and tests NOT yet written here.
Scope is private manual-confirmed planning, a task DAG, 30 civil days and self-reported
progress. It is NOT an AI plan, verified course catalog, skill knowledge graph, or
proof of mastery. Full AI/resource-validation scope stays pending. Parent allocated
migration **151** to the storage owner; this design branch does not create SQL.

## Public JSON DTOs

All IDs canonical lowercase nonzero UUID; revisions int64 positive; source match
revision follows existing bounded positive int. All request object keys below are
exact/required unless explicitly optional, duplicate/unknown/null rejected.

```ts
type Goal = { title:string; target_role:string; skills:string[]; user_confirmed:true };
type Resource = { title:string; url:string }; // user-provided HTTPS only
// No caller-supplied quote/text/owner/digest. Server rebuilds evidence from real pins.
type SourceRef =
 | {kind:'match_requirement'; report_id:string; revision:number; requirement_id:string}
 | {kind:'interview_review_dimension'; run_id:string;
    dimension_id:'relevance'|'reasoning'|'evidence_specificity'|'communication'};
type Task = {
 id:string; title:string; description:string; skill_keys:string[];
 estimate_minutes:number; scheduled_date:string; dependency_ids:string[];
 resources:Resource[]; source_refs:SourceRef[];
};
type PlanContent = {
 confirmed_goal:Goal; timezone:string; window_start:string;
 daily_capacity_minutes:number; tasks:Task[];
};
type Create = PlanContent & {explicit_confirm:true; idempotency_key:string};
type Edit = PlanContent & {expected_revision:number; explicit_confirm:true; idempotency_key:string};
type Replan = {
 expected_revision:number; window_start:string;
 assignments:{task_id:string; scheduled_date:string}[];
 explicit_confirm:true; idempotency_key:string;
};
type CheckinWrite = {
 expected_revision:number; task_id:string; kind:'progress'|'complete';
 note:string; reported_date:string; idempotency_key:string;
};
type RevokeWrite = {expected_revision:number; reason:string; idempotency_key:string};
type DeleteWrite = {expected_revision:number; idempotency_key:string};
type Checkin = {
 id:string; task_id:string; kind:'progress'|'complete'; note:string;
 reported_date:string; created_at:string; // server UTC instant, not achievement proof
};
type Revocation = {id:string; checkin_id:string; reason:string; created_at:string};
type TaskProgress = {
 task_id:string; status:'planned'|'completed';
 completed_checkin_id:string|null; completed_at:string|null;
};
type SourceState = {
 changed:boolean; // current source revisions differ, but fixed evidence is still authorized
 match_changed:boolean; interview_source_changed:boolean;
};
type RoadmapView = PlanContent & {
 id:string; revision:number; origin:'manual_confirmed'; window_days:30;
 task_progress:TaskProgress[]; checkins:Checkin[]; revocations:Revocation[];
 created_at:string; updated_at:string; source_state:SourceState;
};
type Summary = {
 id:string; revision:number; title:string; timezone:string; window_start:string;
 task_count:number; completed_task_count:number; updated_at:string;
};
type RevisionSummary = {revision:number; operation:'create'|'edit'|'reschedule'|'checkin'|'revoke'; created_at:string};
```

View resource items additionally return `verification_status:'unverified'`; input
MUST NOT accept verified claims. Source evidence display is a separate authorized
projection from existing match.Get / interview.Output; do not invent a new source
text schema or expose raw private provider output. Roadmap stores source refs and
server-derived lifecycle pins, not caller-authored evidence. Task skill_keys must
refer to strings listed in confirmed_goal.skills (exact equality, no normalized merge).

## HTTP

Prefix `/api/v1/career`; private web principal, current membership, API keys denied,
early no-store/nosniff/private log suppression. Normal `{success:true,data}` envelope.
List methods return data[] and total. All mutations return immutable resulting
RoadmapView except Delete `{success:true}`. All writes have durable idempotency.

| Method | Route | Request | Status |
|---|---|---|---|
| POST | /roadmaps | Create | 201 |
| GET | /roadmaps?limit&offset | no body | 200 Summary[] + total |
| GET | /roadmaps/:id?revision=N | omitted latest; explicit N>=1 | 200 RoadmapView |
| GET | /roadmaps/:id/revisions?limit&offset | no body | 200 RevisionSummary[] + total |
| PUT | /roadmaps/:id | Edit | 200 RoadmapView |
| POST | /roadmaps/:id/reschedules | Replan | 200 RoadmapView |
| POST | /roadmaps/:id/checkins | CheckinWrite | 201 RoadmapView |
| POST | /roadmaps/:id/checkins/:checkin_id/revoke | RevokeWrite | 200 RoadmapView |
| DELETE | /roadmaps/:id | DeleteWrite | 200 |

limit default20, range1..100; offset default0,0..10000. No other query accepted.
Errors 401/403 identity/member,404 missing/foreign/deleted source,409 CAS/idempotency/
completed-state conflict,422 shape/date/DAG/capacity/budget. Safe structured reason
may identify invalid task IDs already submitted by owner, never another user's data.
No partial save: cycle/capacity/overflow fail the whole command with useful reasons.

## Dates, scheduling, states

- Dates are strict YYYY-MM-DD civil dates in the user-selected validated IANA zone.
  timezone is immutable per plan (Edit must equal existing). No UTC reinterpretation,
  no fixed24h math; future timezone change means a separate explicitly created plan.
- A window includes window_start through +29 civil days. Uncompleted task dates must
  be inside it; stable completed items may remain outside after Replan and are shown
  as completed history. Reported dates are self-reported, not inferred from UTC clock.
- Complete/progress reported_date must be >= original plan window_start and <= today's
  civil date in plan timezone. Backdated records are clearly marked self-reported;
  created_at is always server time. Replan does not rewrite the original lower bound.
- Tasks cannot split automatically. A user can explicitly replace ONLY uncompleted
  tasks with several new IDs, provided full DAG/capacity/source checks still pass.
- DAG only task dependencies, not a complete skill graph. IDs unique; edges unique,
  no self/dangling/cross-plan edges, no cycle. Same-day prerequisite is allowed, but
  complete requires every direct dependency already completed. Progress is not done.
- Daily capacity1..720 minutes; estimate1..720. Scheduled uncompleted estimates sum
  within capacity. No truncation, overflow past day30, dropped tasks, or fabricated
  duration compression. Empty calendar dates are valid rest days.
- Edit supplies all tasks. Completed tasks cannot be omitted or changed in ANY field,
  including exact text, skills, resources, provenance, dates and dependencies. Task
  progress/checkins/revocations are never accepted in Edit; server preserves them.
- Replan assignments enumerate exactly every uncompleted ID once, no completed ID;
  it changes only window_start and those scheduled_date values. All other content,
  completed IDs/text/evidence/dependencies/history stays unchanged.
- No automatic scheduler in first implementation. Explicit user assignments are a
  real versioned replan, not AI. A later deterministic preview can propose assignments
  without persisting; accepting must use the same full Replan+expected_revision/key.
- complete on already-completed task is409 unless exact same receipt replay. progress
  cannot increment mastery/proficiency. A revoked event remains immutable and visible.
- Revoke creates a separate immutable Revocation and new aggregate revision. A complete
  checkin cannot be revoked while a completed descendant depends on its task; user
  must explicitly revoke downstream completions first. No silent cascade undo.
- Once completion is revoked, the task is planned and must fit the current30-day
  window/capacity again. If its historical date no longer fits, revoke must fail409
  rather than silently rewrite its date: UI first chooses a window that includes it
  using Replan (completed task remains fixed), then explicitly revokes. This preserves
  immutable completion evidence while providing an actual recovery path.

## Bounds and historical snapshots

1..100 tasks; <=10 dependencies/task and <=500 total edges; <=30 distinct goal skills;
<=5 resources and <=5 source_refs/task; <=200 checkin records + <=200 revocations per
plan; <=1000 aggregate revisions; <=20 active roadmaps per owner; owner snapshot budget
100MiB (sum stored bytes, not latest only). JSON whole-request <=256KiB including JSON
escaping, snapshot <=1MiB. Title/target_role/resource title/skill <=200 Unicode points,
description/checkin note/revocation reason <=2000. Notes may be empty; reason nonempty.
URLs <=2048 bytes. Exact text preserved, reject invalid/control/bidi text with shared
safe helpers; no normalization or silent trim. Resource URL only HTTPS, nonempty host,
no userinfo/control characters; no request/fetch/DNS/preview/image loading. Resource
validation is syntax/safety only, never claim availability or verified pedagogy.

Every mutation stores a complete immutable snapshot at next aggregate revision.
Historical Get returns historical progress state; current source_state is explicitly
live metadata. Static task/checkin IDs stay stable, even when a snapshot is historical.
No unbounded full-history load to render latest; bound snapshot and indexed metadata.

## Source binding, manual independence, deletion

confirmed_goal is independently user-authored; no goal_id import/reference in v1.
Existing D1 goals have no historical snapshots and DeleteGoal is not yet cascade-aware.
Thus deleting an unrelated CareerGoal must not delete these plans. Optional explicit
CareerGoal import/integration remains later scope with its own lifecycle decision.

Source refs may be empty for a pure manual plan. Nonempty refs must resolve to exact
owned match revision+requirement or successful validated review output+dimension.
Sources must all have the same resume/JD immutable basis. Match unknown remains unknown;
review scores remain model_subjective. No automatic interpretation as verified gap.
New pending-task refs must remain within the plan's established basis (the source identity is fixed at creation); a manual plan cannot acquire linked
sources through Edit. Manual-to-linked or another basis requires an explicitly new
plan, never implicit transfer/copy of completion history.

Persist the UNION of all source dependencies ever referenced by any retained plan
version, even if a later Edit removes that task/ref. Otherwise old snapshots could
retain private content after a source deletion or callers could detach to evade it.
Every current/history read and mutation rechecks active owner/member and all retained
source dependencies. New source revisions set source_state.changed, never silently
rebind. Explicit-confirm edits/replans affirm continued use of pinned historical
sources; UI must show changed-source warning before enabling that confirmation.

Parent approved: explicit deletion of any linked document/structure/match/session/run
must atomically cascade this derived plan, all snapshots/checkins/revocations/source
edges, and clear minimal receipt pointers/content while preserving opaque owner/key
receipt tombstones. Deletion UI must disclose impact on linked plans. Pure manual
plans have no edges and MUST NOT be removed by unrelated source deletion. Source
revocation denies data immediately; never show cached old text after403/404.
No auto-detach or copying deleted source evidence into an allegedly manual plan.

Within same owner/source locking transaction: authorize -> locate scoped receipt ->
validate identical operation fingerprint and live references -> replay OR CAS ->
validate domain/source/capacity -> save snapshot+receipt atomically. Fingerprint
includes operation/path/body/expected_revision; raw idempotency key not exposed.
Deletion has a non-resurrection receipt (old key cannot re-create deleted row); include
session/document and plan deletion races in PG tests. SQL delete is not backup/WAL
secure erasure or removal of user downloads.

## Reserved work ownership / pending tests

Parent owns assignment. Migration151/repository to persist_generation_intent. Domain,
HTTP, and UI separate owners after this freeze. This branch owns only this document.
No production model toggle, Mac work, network publication or paid calls are authorized.

Required tests: task/DAG/date/DST/capacity/full failure and completion immutability;
source exact pins/unknown vs gap/subjective feedback; CAS and concurrent completion;
receipt replay after later revisions and deletion; actual native-source→match/review→
plan→checkin→replan→undo→source-delete PostgreSQL/HTTP chain; private API keys/headers;
UI unknown writes keep same key, scope/race invalidation, history read-only, resource
unverified labels. Unit tests alone are not AI/browser/whole-product acceptance.

## Final parent amendments (authoritative over earlier no-preview wording)

1. Add POST `/roadmaps/:id/reschedule-preview` with CareerRoadmapPreviewWrite:
   expected_revision/window_start/daily_capacity_minutes. It is a read-only proposal,
   not consent/permission, and sends no model or queue task.
2. Stable UUID Kahn topological ordering, placing each unfinished task on its earliest
   day with capacity and dependency constraints. Same-day dependency allowed. New
   window's completed original tasks consume their actual planned estimate capacity;
   outside-window completions remain untouched historical records.
3. Return algorithm_version/base_revision/window_start/daily_capacity_minutes/
   assignments/digest. Digest SHA256 binds version, ENTIRE immutable current snapshot
   (ID/revision/content/completed history), requested window/capacity and assignments,
   not only the assignment array. Stable canonical serialization required.
4. POST reschedules now accepts CareerRoadmapRescheduleWrite: preview request +
   algorithm_version/assignments/digest/explicit_confirm=true/idempotency_key. Under
   owner lock repository must recompute preview and compare the complete result,
   after idempotent receipt recovery. Stale/tampered preview409, no partial apply.
   PUT still supports explicitly manual dates while respecting completed invariants.
5. Failed deterministic preview returns422 with safe reason and FULL unscheduled task
   IDs (including descendants blocked by impossible prerequisites), not truncated
   success. No implicit task splitting, minute truncation, task loss or overflow.
6. Authoritative types/interfaces are internal/types/career_roadmap.go and
   internal/types/interfaces/career_roadmap.go. Resource verification is a view-level
   constant resource_verification='unverified', not writable per-resource claims.
   Skill keys max30/task; resource URL≤2048 bytes, forbid control/bidi/userinfo, never
   fetch. Capacity and task estimate each1..720; source refs≤5/task. Civil year1..9999
   and valid IANA/UTC; +29-day end must remain valid. Replan capacity may change.
7. Snapshot fields include original_window_start, needed for self-reported checkin
   date lower bound. Every checkin future-date check uses that plan's timezone today.
   Owner100MiB budget includes every retained snapshot/event; receipt replay happens
   before new capacity rejection and cannot be lost because latest quota is full.
8. Namespace proposed for pure domain: internal/careerroadmap. Freeze signatures:
   `ValidateContent(content types.CareerRoadmapPlanContent) error`;
   `ValidateEdit(previous *types.CareerRoadmapSnapshot,next types.CareerRoadmapPlanContent) error`;
   `Preview(current *types.CareerRoadmapSnapshot,in types.CareerRoadmapPreviewWrite) (*types.CareerRoadmapPreview,error)`;
   `ApplyCheckin(current *types.CareerRoadmapSnapshot,event types.CareerRoadmapCheckin,now time.Time) (*types.CareerRoadmapSnapshot,error)`;
   `ApplyRevocation(current *types.CareerRoadmapSnapshot,event types.CareerRoadmapRevocation,now time.Time) (*types.CareerRoadmapSnapshot,error)`.
   Domain functions are pure, return owned copies, no clock/network/storage. Domain
   checks do not grant source access or receipt authority. Repository allocates event
   UUIDs/server times, sets next revision/timestamps and rechecks source/owner budget.
   ValidateContent treats tasks as initially planned; ValidateEdit/Preview validate
   completed-aware window/capacity against prior snapshot rather than dropping history.
   If domain author needs helper signatures, coordinate without renaming these contracts.

9. Parent final deletion receipt decision: Delete returns only error at repo/service
   layer, HTTP success:true. Same-key successful deletion recovery may retain only
   scope/key/operation and opaque target+expected-revision fingerprint, no private
   text or resurrectable target pointer. Other historic mutation keys tombstone404.

## HTTP/service source handoff

Private service/handler/ten routes and production DI wiring now have implementation
SOURCE in this branch. This is not a test/runtime acceptance claim. Requires the
independently owned migration151 + repository constructor
`NewCareerRoadmapRepository(db *gorm.DB) interfaces.CareerRoadmapRepository` and pure
domain implementation. Service hashes canonical idempotency keys, derives server
Now, rejects missing explicit confirmation, and never binds owner/source text/model.
Repository still owns all transactional source/domain/receipt/CAS/budget decisions.

Handler strictly checks top-level and nested required fields, arrays not null,
resource/source tagged-union keys, dates through downstream domain, and revision
query canonical integers. API-key routes, no-store headers, masked safe errors,
constructor no-model/no-queue and opaque-key transfer have synthetic test SOURCES.
No Go compilation or tests ran here; only gofmt and git diff --check.

ExplicitConfirm covers the user's decision to continue with the displayed pinned
historical evidence. When source_state.changed is true UI must warn and reset its
checkbox. No separate server nonce is implemented; do not promise elimination of all
acknowledgment races. Pins never silently update, and actual deletion/revocation is
always a hard repository denial, not bypassed by this confirmation boolean.

## Native-source real-PG integration source

`career_roadmap_integration_test.go` extends existing exerciseMatchHTTP after its
native PDF/DOCX parsing, persisted structures and actual match review, without SQL
plan/checkin inserts. It creates a linked manual plan and a no-source manual control;
HTTP create/edit/same-key historical recovery, checkin, deterministic preview/apply,
completed original content preservation, revoke dependency conflicts/history and
version pagination run through real151 repository. Source deletion must deny linked
history/replay but preserve pure manual control; explicit control deletion then tests
opaque delete replay and create tombstone. Cross-owner and full-access API keys deny.
This test SOURCE awaits151/domain/main serial execution; it is not a passed result.

Capability status for roadmap/progress is foundation/manual_confirmed, never full
AI-route availability. Whole-product stage remains prototype. Existing dashboard
learning_checkin_count remains null pending a separate real aggregate implementation;
no fabricated zero/chart is introduced by this change.
