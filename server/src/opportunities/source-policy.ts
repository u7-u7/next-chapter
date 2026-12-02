export const sourceMaxBytes = 80 * 1024 * 1024
export const stapplyPolicies = {
  feishu_hire: { maxBytes: sourceMaxBytes, maxRows: 100_000, timeoutMs: 180_000, diskFirst: false },
  jd: { maxBytes: sourceMaxBytes, maxRows: 100_000, timeoutMs: 180_000, diskFirst: false },
  bytedance: { maxBytes: sourceMaxBytes, maxRows: 100_000, timeoutMs: 180_000, diskFirst: false },
  beisen_legacy: { maxBytes: sourceMaxBytes, maxRows: 100_000, timeoutMs: 180_000, diskFirst: false },
  // These are explicit per-source budgets, not a larger arbitrary-download allowance.
  moka: { maxBytes: 128 * 1024 * 1024, maxRows: 80_000, timeoutMs: 480_000, diskFirst: true },
  beisen: { maxBytes: 384 * 1024 * 1024, maxRows: 220_000, timeoutMs: 480_000, diskFirst: true },
  wintalent: { maxBytes: sourceMaxBytes, maxRows: 30_000, timeoutMs: 240_000, diskFirst: true },
} as const
export type StapplySlice = keyof typeof stapplyPolicies

export function sourceResponseLimit(url: URL): number {
  if (url.hostname === 'storage.stapply.ai' && url.pathname === '/jobs/v1/manifest.json') return 2 * 1024 * 1024
  if (url.hostname === 'storage.stapply.ai' && url.pathname === '/jobs/v1/moka/companies.csv') return 2 * 1024 * 1024
  const match = /^\/jobs\/v1\/([^/]+)\/jobs\.csv$/.exec(url.pathname)
  const slice = match?.[1]
  if (slice && Object.hasOwn(stapplyPolicies, slice)) return stapplyPolicies[slice as StapplySlice].maxBytes
  return 4 * 1024 * 1024
}
