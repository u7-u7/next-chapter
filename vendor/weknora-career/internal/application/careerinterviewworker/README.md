# Trusted private interview worker component (not runtime integration)

Run(ctx, runID) only: no queue publishing, handler or scheduler registration.
Config defaults disabled. Caller-bearing contexts are rejected. Repo Claim derives
owner from persisted locked run; only model lookup/send receive that owner context.
Repository ContinueSend/Complete/poll keep worker context, no caller authority.

Claim -> exact lease/binding/input validation -> frozen model Select and protocol
hash comparison -> durable ConsumeSend once -> private Permit -> native adapter.
Mandatory immediate ContinueSend and 250ms bounded background polling revoke local
transport on source/member/session changes. Adapter invokes native Chat once and
worker supplies original validated successful bytes to repo Complete for independent
strict parse. No raw output is logged or persisted by worker. References released
promptly after completion; Go memory cannot be reliably erased and no erasure claim
is made. Native cancellation cannot retract data already sent.

ConsumeSend unknown: do not send, do not attempt guessed completion, ErrUncertain.
Every post-consume adapter failure/panic/cancel remains possible delivery and sends
only safe delivery_unknown classification. Invalid provider bytes are discarded.
Preconsume failures are only model_unavailable, configuration_changed, invalid_input,
or cancelled. Complete runs under bounded uncancelled worker context; any database
error returns ErrUncertain and no model retry. Any completion false is conservatively ErrUncertain, even for safe failures:
the repository also returns false when a failure became terminal, but that cannot
be distinguished here from lost lease/source deletion. No second Complete is
attempted. Status must be read separately; ErrUncertain MUST NOT trigger send retry.

One local execution slot; repository claim/lease fences handle cross-process races.
Nil Run result means invocation handled, NOT model success. Busy is explicit; caller
must not turn it into a new run or fresh consent. Reconcile/queue dispatch is not
implemented here: migration-148 only permits queued unconsumed runs, never unknown
or timeout sends. No automatic requeue is introduced by this component.

Source-only synthetic tests cover controlled native successful send/raw preservation,
repeat claim, uncertain/denied consume, immediate revoked fence, changed config or
payload, polling cancellation, no caller context at repository, disabled default,
completion ambiguity, panic and invalid provider output. No tests or compilation
run in this worktree; parent owns test window. No live model/network call.
