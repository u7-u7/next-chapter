> 工程契约文档：其中的历史增量阶段不代表当前完整能力。当前状态与未完成范围以[项目说明](../../README.md)和[验证范围](VERIFICATION.md)为准。

# Roadmap / progress UI design — contract alignment draft

Status: design only, 2026-10-30. Base ca85bfcb2. No API, route, migration,
component or test is implemented by this document. HTTP names and DTOs remain
owned by the backend contract author; the concepts below are not a wire contract.

## Product boundary

Implement a useful private loop: manually confirm tasks and dependencies → preview
an explainable deterministic 30-day schedule → explicitly save → edit → record
self-reported study → undo a mistaken report with history → preview and accept a
replan without rewriting completed work. It must operate without pg_search, an
external URL fetch or a model. Label it **“人工计划 · 规则排程”**, never “AI 已为你定制”.

The full requested AI roadmap remains in scope: future evidence-based JD gaps and
interview feedback, resource recommendations and adaptive generation require their
own real implementation, privacy consent and acceptance. This first loop does not
claim to measure skill mastery, verify learning or complete that AI capability.

## Information architecture

### `/career/roadmap`

- Header: selected plan, persistent revision, manual-plan badge, visible boundary.
- Plan chooser: owned plans, explicit pagination and total, no first-page totals.
- Overview: goal text, start calendar date, explicit IANA timezone, 30-day window,
  daily minute budget, completed versus scheduled versus unscheduled tasks.
- Task editor: stable task identity, title, user-confirmed skill/stage labels,
  estimated minutes, dependencies, user-entered notes/resources. Editing a saved
  task is a draft until an explicit save. Existing completed snapshots are locked.
- Dependency view: accessible ordered table and dependency selectors; a graph is
  optional, never the only editing surface. No drag-only interaction.
- Schedule: 30 calendar-day columns/list sections, task titles and minutes,
  dependency explanations, overflow section. A task is not silently omitted to
  make a plan fit. Calendar date is not a UTC-midnight instant.
- Replan drawer: old/new day and duration, added/removed/unchanged tasks, completed
  items retained, unscheduled reasons. Preview does not mutate the plan. Accept
  button identifies the exact preview and base revision; close discards only draft.
- Empty/loading/errors are distinct; no seeded demo substituted for missing data.

### `/career/progress`

- Uses the same selected plan/task identities, never a separate local mock store.
- Day picker in the plan timezone with a visible date; overdue is descriptive,
  not a claim the user has failed. Date changes never automatically submit work.
- Task detail: planned estimate, dependencies, existing self-reported entries,
  explicit completion state, notes and resources marked unverified.
- Check-in form: user-selected task/date, actual minutes and note as permitted by
  frozen contract, separate completion assertion if supported. No infer-complete
  from elapsed browser time, page visits or accumulated minutes.
- Undo: confirm the specific check-in, show effect on completion/dependent tasks,
  append an auditable reversal rather than silently deleting evidence. A second
  click must not append a second reversal. Server is authoritative on legality.
- History: paginated records with action/time/revision, reversed records visibly
  retained. No fake streaks, skill scores or cross-page aggregate calculations.
- Summaries only from server totals or an explicitly complete dataset. Label
  completion as “用户自报完成”, not certified proficiency.

## Interaction states

Scope absent → locked (no private fetch).
Scope ready → loading → empty / loaded / failed.
Loaded → local draft → preview pending → preview ready → explicit accept pending
→ persisted result. Cancel before accept does not write. Cancel an HTTP wait after
accept means **result unknown**, not server rollback.

Any mutation: freeze body + canonical UUID key (when supported) + target + base
revision before dispatch; disable duplicate dispatch for that target. Successful
receipt updates state only for its original scope/selection. An unknown network
or 5xx outcome retains the exact request/key; no automatic new request, revised
body or replan. Explicit read/replay recovery must follow server receipts.

409 is a known conflict, not network uncertainty. Keep local edits, read current
revision, show a diff, require explicit reconciliation before a new CAS write.
Never transfer a completion/undo to a different task merely because its row index
or label matches. A changed preview/revision cannot be silently accepted.

The editor compares the base revision, the local draft and the latest revision.
It can preserve disjoint task edits after explicit review. Conflicting edits,
delete versus edit and a newly completed task that the draft would change
keep the draft unsaved and show the reason. Loading a reconciled draft clears
the save confirmation. Check-ins and revocations remain server-owned.

Scope change: abort reads, advance epoch, clear all persisted private state and
unsubmitted drafts/keys; late responses cannot restore them. Final 401/403/404:
clear private records and cancel outstanding reads, lock new writes, retain only
minimal same-scope opaque recovery identity and explicitly local unsent text if
safe. Unmount pickers containing private titles. Explicit access recheck must not
cause a preview, new UUID, resubmission or mutation. Explain that local recovery
keys are lost when leaving if they are only in memory; do not persist private
payloads in localStorage.

## Resource and source display

All notes/titles/resources are untrusted plain text. No v-html, arbitrary embedded
media or backend URL fetch. User-entered resource URLs are “用户提供，未验证”; permit
only safe HTTPS links with explicit navigation, noopener/noreferrer and no
implicit preview request. Invalid/special-scheme URLs remain text. Do not imply a
resource remains live or is endorsed. Optional source references must stay owner
scoped and immutable-version-bound; deletions must not leak a cached source title.
Manual plans remain usable without private source integration.

## Backend decisions required before implementation

1. Exact persisted objects, revisions, supported CRUD and receipt recovery routes.
2. DAG limits, ordering/tie-break, task splitting policy, budget overflow semantics,
   inclusive 30-day date bounds, dependency same-day versus later-day semantics.
3. Whether a completed task is immutable content or a frozen completion snapshot;
   undo after dependent completion, editing/deleting an ancestor and replan rules.
4. Check-in duplicate identity, completion versus partial work, reversal target,
   allowed date range/future date policy, duration bounds and history capacity.
5. Replan preview identity/expiry and exact CAS acceptance binding; unknown accept
   must recover original receipt even if a later revision exists, not reschedule.
6. Plan deletion/tombstone replay behavior, total pagination and aggregate DTOs.
7. Timezone changes after check-ins: preserve original date/timezone evidence;
   never reinterpret old entries under the newly selected browser timezone.

## Acceptance scenarios to implement after contract freeze

- Real create/save/reload/edit across both pages; persisted data survives reload.
- Cyclic/missing/self dependencies, overflow, deterministic tie-break, 30-day end,
  daylight-saving transitions; no silently dropped task.
- Partial work vs completion, explicit undo history, duplicate click, original
  request replay; completed item survives replan unchanged.
- Preview close writes nothing; changed revision cannot accept an old preview.
- Unknown create/check-in/accept/undo retain original key/body; 409 needs review.
- Deferred reads/writes after scope or selection changes cannot revive private data.
- 401/403/404 clear caches; access recovery never writes; cross-owner reads denied.
- Keyboard dependency editing, Chinese labels, light/dark, narrow screen, visible
  empty/error/loading states; external-resource text remains inert.

These are planned tests, not executed results. No compiler or test was run for
this design. Browser, service and real PostgreSQL acceptance remain future work.

## Alignment with backend proposal 6411773bf

These choices are now agreed at design level; exact DTOs are still pending.

- All writes advance a single aggregate int64 revision with immutable full
  snapshots; original successful-key recovery returns the original version, not
  an implicitly refreshed current result. Older revision view is visibly read-only.
- Tasks have stable canonical UUIDs; same-day dependencies may be scheduled, but
  completion requires their predecessors to have actually been marked complete.
- Completed task text/dependencies/source/date remain unchanged through replan;
  show completed history outside a newly moved 30-day window. Undo preserves its
  original event; completed dependents must first be explicitly undone individually.
- `progress` versus `complete` are explicit self-report kinds. Do not implement an
  actual-minutes field unless the final DTO supports it. Reported date and server
  recorded-at are distinct; future report dates are rejected by the server.
- Pure manual plans do not require resume/JD sources. Optional source references
  are server-reconstructed match requirements or successful interview review
  dimensions with one compatible immutable basis. UI does not supply quote text,
  and missing evidence is not automatically a proven skill gap.
- Deleting a linked private source deletes the dependent plan, snapshots and
  check-ins under the approved privacy policy; show this impact before source
  deletion. This is different from replan preservation, not a silent loss during
  replan. Manual unlinked plans are not deleted. Opaque receipts cannot resurrect
  deleted records. No automatic detach/copy of deleted private material.
- Resources are HTTPS-only user input, no userinfo or credential-looking links;
  still unverified. The frontend must not broaden the backend URL policy.

One open decision was sent to the contract author: authoritative deterministic
preview route and tie-break policy, versus a fully specified client algorithm. The
UI will not invent a wire endpoint or independent scheduling semantics.

## Frozen scheduling contract alignment (40f5e78c3 / 3018e5331)

Contract author confirmed the server owns preview and recomputes acceptance under
owner lock. Use `POST /roadmaps/:id/reschedule-preview` with expected_revision,
window_start and daily_capacity_minutes. Its result includes algorithm_version,
base_revision, window_start, capacity, assignments and digest. Explicit apply to
`/reschedules` includes the same parameters/version/digest/assignments plus
explicit_confirm and the stable idempotency key. Never recalculate or tweak a
preview client-side and silently reuse its digest. New settings require a new
preview; a stale/unknown apply retains the original request for receipt recovery.

Scheduling uses stable-UUID Kahn ordering and earliest feasible civil day. Completed
items inside the new window consume their original minutes; those outside remain
visible historical completion and do not consume current window capacity. Failure
is all-or-nothing, not a shortened task list. The UI explains capacity/dependency
failure without reducing estimates or deleting tasks automatically.

Final check-in fields have no minutes: only note, reported date and progress or
complete kind. Do not show an actual-minutes input or fabricated time-spent chart.
Goal is independently hand entered. Source identity is fixed at creation; changing
manual to linked requires a new plan and must not copy completed records. The
resource-verification marker is a view-level `unverified` field, not a client
resource-input field. See the frozen backend types for exact DTO field names.

This alignment closes the preview-route design question above. It remains design
only: no route/components implemented, no tests or compiler run.
