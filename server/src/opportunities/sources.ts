import { createHash } from 'node:crypto'
import { createReadStream } from 'node:fs'
import { Transform } from 'node:stream'
import { pipeline } from 'node:stream/promises'
import { parse } from 'csv-parse'
import { AppError } from '../errors.js'
import { normalizeStapply, normalizeTencent, objectValue, sourceDate, stringValue } from './normalize.js'
import { sourceHttp, sourceJson, validateSourceUrl, type SourceHttp } from './source-http.js'
import type { NormalizedOpportunity, OpportunitySnapshot, OpportunitySourceDefinition } from './types.js'
import { verifiedSourceFile } from './source-cache.js'
import { stapplyPolicies, type StapplySlice } from './source-policy.js'
import { employerSources } from './source-employers.js'
import { mokaCompanyNames } from './moka-companies.js'

export const stapplyManifestUrl = 'https://storage.stapply.ai/jobs/v1/manifest.json'
export { sourceMaxBytes } from './source-policy.js'
export type { StapplySlice } from './source-policy.js'
const tencentPageSize = 100
const tencentMaxPages = 100
interface SliceMetadata { csv: string; rows: number; size_bytes: number; sha256: string; columns: string[] }
interface SourceOptions { http?: SourceHttp; now?: () => string; cacheDirectory?: string }
function sourceFailure(code: string, message: string) { return new AppError(502, code, message) }

function manifestSlice(manifest: unknown, slice: StapplySlice): { metadata: SliceMetadata; snapshotAt: string; stale: boolean } {
  const value = objectValue(manifest), entry = objectValue(objectValue(value?.by_ats)?.[slice])
  const policy = stapplyPolicies[slice]
  const snapshotAt = sourceDate(value?.generated_at)
  if (value?.version !== '2.0' || !snapshotAt || !entry) throw sourceFailure('job_source_manifest', '岗位快照版本或来源元数据不符合已支持的格式。')
  const csv = stringValue(entry.csv), rows = entry.rows, bytes = entry.size_bytes, digest = stringValue(entry.sha256), columns = entry.columns
  if (csv !== `https://storage.stapply.ai/jobs/v1/${slice}/jobs.csv` || !Number.isSafeInteger(rows) || Number(rows) < 0 || !Number.isSafeInteger(bytes) || Number(bytes) < 1 || !/^[a-f0-9]{64}$/i.test(digest) || !Array.isArray(columns) || !columns.length || !columns.every(column => typeof column === 'string') || new Set(columns).size !== columns.length) throw sourceFailure('job_source_manifest', '岗位分源大小、行数、字段或摘要不符合要求；不会下载全量数据。')
  if (Number(rows) > policy.maxRows || Number(bytes) > policy.maxBytes) {
    throw sourceFailure('job_source_manifest', `来源清单声明 ${rows} 行、${bytes} 字节，超出该来源上限（${policy.maxRows} 行、${policy.maxBytes} 字节），未下载岗位文件。`)
  }
  for (const column of ['global_id', 'url', 'title', 'company', 'ats_type', 'description', 'fetched_at', 'is_stale']) if (!columns.includes(column)) throw sourceFailure('job_source_columns', '岗位快照缺少必要字段。')
  validateSourceUrl(csv)
  const stale = Object.hasOwn(objectValue(value.stale_sources) ?? {}, slice)
  return { metadata: { csv, rows: Number(rows), size_bytes: Number(bytes), sha256: digest.toLowerCase(), columns }, snapshotAt, stale }
}

export async function fetchStapplySlice(slice: StapplySlice, callerSignal: AbortSignal, options: SourceOptions = {}): Promise<OpportunitySnapshot> {
  const policy = stapplyPolicies[slice]
  const deadline = () => AbortSignal.any([callerSignal, AbortSignal.timeout(policy.timeoutMs)])
  const download = deadline(), http = options.http ?? sourceHttp
  const manifest = await sourceJson<unknown>(stapplyManifestUrl, download, http)
  const { metadata, snapshotAt, stale } = manifestSlice(manifest, slice)
  const companyName = slice === 'moka' ? await mokaCompanyNames(manifest, download, http) : null
  const path = policy.diskFirst ? await verifiedSourceFile(slice, metadata, download, http, options.cacheDirectory) : undefined
  // A slow download must not consume the time reserved for parsing a verified
  // snapshot. The caller can still cancel either stage.
  const signal = path ? deadline() : download
  const body = path
    ? createReadStream(path, { signal })
    : (await http(metadata.csv, { signal, maxBytes: policy.maxBytes, timeoutMs: policy.timeoutMs })).body
  const digest = createHash('sha256'), decoder = new TextDecoder('utf-8', { fatal: true })
  let bytes = 0, receivedCount = 0, invalid = 0, duplicates = 0, staleRows = 0
  const jobs = new Map<string, NormalizedOpportunity>()
  const inspect = new Transform({ transform(chunk: Buffer, _encoding, done) {
    try { bytes += chunk.length; if (bytes > policy.maxBytes) throw sourceFailure('job_source_size', '岗位快照超过分源读取上限。'); decoder.decode(chunk, { stream: true }); digest.update(chunk); done(null, chunk) } catch (error) { done(error instanceof Error ? error : new Error('Invalid source encoding')) }
  }, flush(done) { try { decoder.decode(); done() } catch (error) { done(error instanceof Error ? error : new Error('Invalid source encoding')) } } })
  const parser = parse({ bom: true, skip_empty_lines: true, max_record_size: 1024 * 1024, columns: (header: string[]) => {
    if (JSON.stringify(header) !== JSON.stringify(metadata.columns)) throw sourceFailure('job_source_columns', '岗位文件字段与发布方清单不一致。')
    return header
  } })
  const transfer = pipeline(body, inspect, parser, { signal }).then(() => null, (error: unknown) => error)
  try {
    for await (const record of parser) {
      signal.throwIfAborted(); receivedCount++
      if (receivedCount > policy.maxRows) throw sourceFailure('job_source_rows', '岗位快照行数超过读取上限。')
      try {
        const row = objectValue(record), normalized = row ? normalizeStapply(row, snapshotAt) : null
        if (!normalized || stringValue(row?.ats_type) !== slice) { invalid++; continue }
        if (companyName) normalized.company = companyName(normalized.company, normalized.sourceUrl)
        if (jobs.has(normalized.externalId)) { duplicates++; continue }
        if (normalized.availability === 'unknown') staleRows++
        jobs.set(normalized.externalId, normalized)
      } catch { invalid++ }
    }
  } catch (error) { parser.destroy(); body.destroy(); await transfer; signal.throwIfAborted(); throw error }
  const failure = await transfer
  signal.throwIfAborted()
  if (failure) throw failure
  if (bytes !== metadata.size_bytes || digest.digest('hex') !== metadata.sha256) throw sourceFailure('job_source_integrity', '岗位快照大小或 SHA-256 与发布方清单不一致，本次内容不会应用。')
  const warnings: string[] = []
  if (slice === 'moka' && !companyName) warnings.push('发布方清单没有 Moka 企业名目录，保留原企业标识。')
  if (receivedCount !== metadata.rows) warnings.push(`发布方声明 ${metadata.rows} 行，实际解析 ${receivedCount} 行；不作为完整快照。`)
  if (invalid) warnings.push(`${invalid} 条记录缺少必要字段、链接无效或文本无法安全解析。`)
  if (duplicates) warnings.push(`${duplicates} 条重复 global_id 已去重，保留原始大小写；不作为完整快照。`)
  if (stale) warnings.push('发布方将此来源标记为采集过期。')
  if (staleRows) warnings.push(`${staleRows} 条过期记录已标为状态未知，不代表岗位关闭。`)
  if (!receivedCount) warnings.push('来源返回空快照，不能据此撤下既有岗位。')
  return { jobs: [...jobs.values()], snapshotAt, complete: receivedCount === metadata.rows && receivedCount > 0 && !invalid && !duplicates && !stale, expectedCount: metadata.rows, receivedCount, warnings }
}

function tencentQuery(page: number, size = tencentPageSize) {
  const url = new URL('https://careers.tencent.com/tencentcareer/api/post/Query')
  url.search = new URLSearchParams({ timestamp: String(Date.now()), countryId: '', cityId: '', bgIds: '', productId: '', categoryId: '', parentCategoryId: '', attrId: '1', keyword: '', pageIndex: String(page), pageSize: String(size), language: 'zh-cn', area: 'cn' }).toString()
  return url.href
}
function tencentPage(value: unknown): { count: number; posts: unknown[] } {
  const result = objectValue(value), data = objectValue(result?.Data), count = data?.Count, posts = data?.Posts
  if (result?.Code !== 200 || !Number.isSafeInteger(count) || Number(count) < 0 || !Array.isArray(posts) || posts.length > tencentPageSize) throw sourceFailure('job_source_tencent_shape', '腾讯岗位接口没有返回可核对的列表与总数。')
  return { count: Number(count), posts }
}
export async function fetchTencent(callerSignal: AbortSignal, options: SourceOptions = {}): Promise<OpportunitySnapshot> {
  const signal = AbortSignal.any([callerSignal, AbortSignal.timeout(180_000)]), http = options.http ?? sourceHttp
  const snapshotAt = (options.now ?? (() => new Date().toISOString()))(), jobs = new Map<string, NormalizedOpportunity>(), warnings: string[] = []
  let expectedCount: number | null = null, receivedCount = 0, complete = true, invalid = 0, duplicates = 0
  for (let page = 1; page <= tencentMaxPages; page++) {
    signal.throwIfAborted()
    const result = tencentPage(await sourceJson<unknown>(tencentQuery(page), signal, http, 4 * 1024 * 1024))
    if (expectedCount === null) expectedCount = result.count
    if (result.count !== expectedCount) { warnings.push('分页过程中原站总数发生变化，不混作完整快照。'); complete = false; break }
    if (expectedCount > tencentMaxPages * tencentPageSize) throw sourceFailure('job_source_tencent_limit', '腾讯岗位总量超过本次分页读取上限。')
    for (const value of result.posts) {
      receivedCount++
      try {
        const row = objectValue(value), normalized = row ? normalizeTencent(row, snapshotAt) : null
        if (!normalized) { invalid++; continue }
        if (jobs.has(normalized.externalId)) { duplicates++; continue }
        jobs.set(normalized.externalId, normalized)
      } catch { invalid++ }
    }
    if (receivedCount >= expectedCount) break
    if (result.posts.length < tencentPageSize || page === tencentMaxPages) { warnings.push('腾讯岗位列表在达到声明总数前结束。'); complete = false; break }
  }
  const check = tencentPage(await sourceJson<unknown>(tencentQuery(1, 1), signal, http))
  if (check.count !== expectedCount) { warnings.push('读取完成后原站总数已变化，不作为完整快照。'); complete = false }
  if (invalid) warnings.push(`${invalid} 条腾讯记录缺少必要身份或文本字段。`)
  if (duplicates) warnings.push(`${duplicates} 条腾讯重复岗位 ID 已去重。`)
  if (!receivedCount) warnings.push('腾讯接口返回空列表，不能据此撤下既有岗位。')
  return { jobs: [...jobs.values()], snapshotAt, complete: complete && receivedCount > 0 && receivedCount === expectedCount && !invalid && !duplicates, expectedCount, receivedCount, warnings }
}

const openDataLicense = '发布方声明：快照 CC0 1.0，仅覆盖 Stapply 持有的权利；岗位原文由雇主创作。保留原站链接与来源时间。'
export const opportunitySources: OpportunitySourceDefinition[] = [
  { id: 'stapply-feishu', name: '开放快照 · 飞书招聘企业', homepage: 'https://data.stapply.ai', kind: 'open-data', license: openDataLicense, fetch: signal => fetchStapplySlice('feishu_hire', signal) },
  { id: 'stapply-jd', name: '开放快照 · 京东', homepage: 'https://zhaopin.jd.com', kind: 'open-data', license: openDataLicense, fetch: signal => fetchStapplySlice('jd', signal) },
  { id: 'stapply-bytedance', name: '开放快照 · 字节跳动', homepage: 'https://joinbytedance.com', kind: 'open-data', license: openDataLicense, fetch: signal => fetchStapplySlice('bytedance', signal) },
  { id: 'stapply-beisen-legacy', name: '开放快照 · 北森招聘（旧站）', homepage: 'https://data.stapply.ai', kind: 'open-data', license: openDataLicense, fetch: signal => fetchStapplySlice('beisen_legacy', signal) },
  { id: 'stapply-moka', name: '开放快照 · Moka 招聘', homepage: 'https://data.stapply.ai', kind: 'open-data', license: openDataLicense, fetch: signal => fetchStapplySlice('moka', signal) },
  { id: 'stapply-beisen', name: '开放快照 · 北森招聘', homepage: 'https://data.stapply.ai', kind: 'open-data', license: openDataLicense, fetch: signal => fetchStapplySlice('beisen', signal) },
  { id: 'stapply-wintalent', name: '开放快照 · 用友大易（Hotjob）', homepage: 'https://data.stapply.ai', kind: 'open-data', license: openDataLicense, fetch: signal => fetchStapplySlice('wintalent', signal) },
  { id: 'stapply-apple', name: '开放快照 · Apple', homepage: 'https://jobs.apple.com', kind: 'open-data', license: openDataLicense, fetch: signal => fetchStapplySlice('apple', signal) },
  { id: 'stapply-google', name: '开放快照 · Google', homepage: 'https://www.google.com/about/careers/applications/jobs/results/', kind: 'open-data', license: openDataLicense, fetch: signal => fetchStapplySlice('google', signal) },
  ...employerSources,
  { id: 'tencent', name: '腾讯官方招聘', homepage: 'https://careers.tencent.com', kind: 'official', license: '腾讯官方公开招聘接口；岗位说明与投递以原站为准，未声明开放数据许可。', fetch: signal => fetchTencent(signal) },
]
