# Private interview runtime

This component is installed by the existing Career production DI and native Asynq
mux, but its independent deployment configuration remains default OFF. `New` has
no network/goroutine side effects; `Start` owns the bounded probe/reconcile loop.
Missing queue, allowlist, model factory or context-aware same-pool probe fails closed.
Composition settings never enable interviews. The synchronous executor is not used.

## Readiness and lifecycle

The production provider requires the exact native `*asynq.Client` from the shared
CareerAsyncQueueBundle. Probe and queue use the same Redis address/DB/auth/TLS and
context-aware pool; a second nominally equivalent client is not a substitute.
A successful probe must be under 30 seconds old; the probe has a 2-second timeout.
The loop reconciles immediately on startup and then every 15 seconds; one cycle is
bounded to 10 seconds. `WithReadiness` gates new intentions and unconsumed confirms,
while existing scoped receipts/history/output/cancel stay available when disabled.

Confirm only commits queued PG state. The current service does not call `Wake`;
new tasks can therefore wait for the next periodic cycle. Stop cancels the runtime
and bounded worker contexts before the shared queue bundle is closed. It cannot
retract an already received request or promise a refund.

## Dispatch is not send authority

Payload is exactly `{"run_id":"canonical UUID"}` (at most 64 bytes), never owner,
source, transcript, credentials, caller-chosen parent, lease or model material.
Each reconcile dispatch uses Asynq's default fresh broker UUID. The PG run ID,
intent, request key, session revision and send binding remain unchanged.
MaxRetry(0), Timeout(35s), Retention(0) remain transport options.

The repository reconciles current sources/owner/head/deadline first. Runtime then
also excludes every non-queued status, consumed send, possible delivery, lease and
expired deadline. PG Claim under the owner lock atomically changes queued to running;
other transports cannot Claim it. ConsumeSend checks that immutable lease and reserves
one unique logical model request before any body. Duplicate broker delivery is thus
not a second send permit. Running (even not yet consumed), unknown, cancelled, expired
or succeeded rows are never redispatched as new requests.

Handle ACKs safe worker Busy/Uncertain results and suppresses private panic details.
ACK is not business success. The original PG deadline/sweep settles interrupted runs;
a GET or old-confirm recovery alone does not advance that timeout. A sending run
crash becomes unknown/delivery_unknown, retains its reservation and cannot resend.
A new model attempt requires a new disclosed intention and independent confirmation.

## Pre-Claim crash recovery correction

A real Redis/PG fault reproduced the old stable-TaskID liveness gap: the broker had
marked a transport active, but an operator-held owner row lock kept PG queued with
no lease/send. After SIGKILL/restart the old transport was archived with MaxRetry0;
its hash reserved the stable ID. With runtime ready and queue unpaused, two more
reconcile cycles still left the valid PG run queued with no body or reservation.
No archive was deleted and no business values or time were edited.

Fresh broker IDs remove only that transport collision. They do not create a new PG
run/intent/authority, retry consumed delivery, reset budgets, or discard the old
archive. See the [recovery design](../../../docs/plans/2026-11-15-career-interview-queue-recovery-design.md).
The native Asynq v0.26.0 `composeOptions` generates a new UUID for every enqueue when
TaskID is not supplied; the repository remains the sole business authority.

Pause/congestion/multiple producers may accumulate transport copies during the
original queued deadline (normally five minutes, shorter for expiring context).
The scan is bounded to 100 PG candidates per cycle. This is a safety/recovery fix,
not an unlimited-throughput or queue-size guarantee; do not turn copies into model
retries. Real broker recovery/concurrency evidence belongs in the acceptance receipt.

## Privacy and verification

Generic task inspectors/actions/projections/cursors and observation/recover middleware
classify privacy by the `career:` task TYPE, including this private interview type.
An ordinary broker UUID must not bypass it. No public individual task mutation or
raw provider diagnostics are introduced. Worker context reconstructs owner and source
pins from the locked immutable PG record, never caller-supplied queue owner fields.

Runtime/worker/model race regressions, readiness/DI, canonical payload, queue options,
safe ACK and type-based privacy checks are separate from actual Redis/HTTP/browser
acceptance. Source tests, synthetic model responses and request counts are not model
quality or monetary costs. Production defaults and real-model prerequisites remain
unchanged; consult the project acceptance ledger for actual passed/failed/not-run scope.
