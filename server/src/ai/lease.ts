// A task is claimed once and never requeued. Its last committed write doubles
// as a heartbeat. All instances compare it to the database clock.
export const liveLease = "updated_at > clock_timestamp() - interval '60 seconds'"
export const heartbeatMs = 10_000
export const recoveryMs = 20_000

/** Never overlap ticks when the database is slow. Drain in-flight work before closing the pool. */
export function repeat(ms: number, work: () => Promise<void>, onError: () => void) {
  let pending: Promise<void> | undefined
  const timer = setInterval(() => {
    pending ??= work().catch(onError).finally(() => { pending = undefined })
  }, ms)
  timer.unref()
  return async () => {
    clearInterval(timer)
    await pending
  }
}
