export const sourceMaxBytes = 80 * 1024 * 1024
export const stapplyPolicies = {
  feishu_hire: { maxBytes: sourceMaxBytes, maxRows: 100_000, timeoutMs: 180_000, diskFirst: false },
  apple: { maxBytes: 32 * 1024 * 1024, maxRows: 12_000, timeoutMs: 180_000, diskFirst: false },
  google: { maxBytes: 24 * 1024 * 1024, maxRows: 10_000, timeoutMs: 180_000, diskFirst: false },
  jd: { maxBytes: sourceMaxBytes, maxRows: 100_000, timeoutMs: 180_000, diskFirst: false },
  bytedance: { maxBytes: sourceMaxBytes, maxRows: 100_000, timeoutMs: 180_000, diskFirst: false },
  beisen_legacy: { maxBytes: sourceMaxBytes, maxRows: 100_000, timeoutMs: 180_000, diskFirst: false },
  // These are explicit per-source budgets, not a larger arbitrary-download allowance.
  // The Dec 13 manifest reached 137 MB (Moka) and 222,368 rows (Beisen).
  moka: { maxBytes: 144 * 1024 * 1024, maxRows: 80_000, timeoutMs: 480_000, diskFirst: true },
  beisen: { maxBytes: 384 * 1024 * 1024, maxRows: 240_000, timeoutMs: 480_000, diskFirst: true },
  // The Dec 18 Wintalent snapshot grew to 104,337,371 bytes and 47,461 rows.
  wintalent: { maxBytes: 128 * 1024 * 1024, maxRows: 60_000, timeoutMs: 240_000, diskFirst: true },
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

export const greenhouseBoards = {
  riotgames: { company: 'Riot Games', host: 'www.riotgames.com', homepage: 'https://www.riotgames.com/en/work-with-us/jobs' },
  duolingo: { company: 'Duolingo', host: 'careers.duolingo.com', homepage: 'https://careers.duolingo.com/jobs' },
} as const
export const smartBoards = {
  bosch: { board: 'BoschGroup', company: '博世 Bosch Group', details: false },
  hmgroup: { board: 'HMGroup', company: 'H&M Group', details: true },
  interikea: { board: 'InterIKEAGroup', company: 'Inter IKEA Group', details: true },
  'western-digital': { board: 'WesternDigital', company: '西部数据 Western Digital', details: true },
} as const
export type GreenhouseBoard = keyof typeof greenhouseBoards
export type SmartBoard = keyof typeof smartBoards
export const greenhouseEndpoint = (id: GreenhouseBoard) => `https://boards-api.greenhouse.io/v1/boards/${id}/jobs?content=true`
export const smartEndpoint = (id: SmartBoard) => `https://api.smartrecruiters.com/v1/companies/${smartBoards[id].board}/postings`
export const smartList = (id: SmartBoard, offset: number) => `${smartEndpoint(id)}?country=cn&limit=100&offset=${offset}`
export const smartMaxPages = 40

// A response can supply a numeric posting ID, never a new destination or query.
export function employerEndpointAllowed(raw: string): boolean {
  if ((Object.keys(greenhouseBoards) as GreenhouseBoard[]).some(id => raw === greenhouseEndpoint(id))) return true
  return (Object.keys(smartBoards) as SmartBoard[]).some(id => {
    const base = smartEndpoint(id)
    if (!raw.startsWith(base)) return false
    const suffix = raw.slice(base.length)
    if (smartBoards[id].details && /^\/\d{1,20}$/.test(suffix)) return true
    const offset = Number(suffix.split('offset=')[1])
    return Number.isSafeInteger(offset) && offset >= 0 && offset % 100 === 0 && offset < smartMaxPages * 100 && raw === smartList(id, offset)
  })
}
