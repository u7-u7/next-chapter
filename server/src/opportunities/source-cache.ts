import { createHash, randomUUID } from 'node:crypto'
import { createReadStream } from 'node:fs'
import { chmod, mkdir, open, readdir, rename, rm, stat } from 'node:fs/promises'
import { resolve, join } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { AppError } from '../errors.js'
import type { SourceHttp } from './source-http.js'
import { stapplyPolicies, type StapplySlice } from './source-policy.js'

interface CacheMetadata { csv: string; size_bytes: number; sha256: string }
export const opportunitySourceCacheDirectory = resolve('.runtime/opportunity-source-cache')

async function fileMatches(path: string, metadata: CacheMetadata, signal: AbortSignal): Promise<boolean> {
  try {
    if ((await stat(path)).size !== metadata.size_bytes) return false
    const hash = createHash('sha256'), stream = createReadStream(path, { signal })
    for await (const chunk of stream) { signal.throwIfAborted(); hash.update(chunk) }
    return hash.digest('hex') === metadata.sha256
  } catch (error) {
    signal.throwIfAborted()
    if ((error as NodeJS.ErrnoException).code === 'ENOENT') return false
    throw error
  }
}
async function prunePrevious(slice: StapplySlice, current: string, directory: string) {
  const pattern = new RegExp(`^${slice}-[a-f0-9]{64}\\.csv$`)
  for (const filename of await readdir(directory)) {
    if (filename !== current && pattern.test(filename)) await rm(join(directory, filename), { force: true })
  }
}

const chunkBytes = 16 * 1024 * 1024
const transient = new Set(['job_source_timeout', 'job_source_interrupted', 'ECONNRESET', 'ETIMEDOUT', 'ERR_STREAM_PREMATURE_CLOSE'])

// Retry only the interrupted portion of large snapshots. A server that ignores
// the initial Range request can still supply a single full, verified response.
async function downloadSnapshot(path: string, metadata: CacheMetadata, http: SourceHttp, timeoutMs: number, caller: AbortSignal) {
  const file = await open(path, 'wx', 0o600)
  const stop = new AbortController(), signal = AbortSignal.any([caller, stop.signal])
  const size = metadata.size_bytes
  async function part(start: number) {
    let end = Math.min(start + chunkBytes, size) - 1
    let offset = start
    for (let attempt = 0; ; attempt++) {
      signal.throwIfAborted()
      try {
        const range = size > chunkBytes || offset ? { start: offset, end } : undefined
        const response = await http(metadata.csv, { signal, timeoutMs, maxBytes: offset ? end - offset + 1 : size, range })
        if (!offset && response.status === 200) end = size - 1
        else if (!range || response.status !== 206 || response.contentRange !== `bytes ${offset}-${end}/${size}`) {
          response.body.destroy()
          throw new AppError(502, 'job_source_integrity', '岗位来源返回的文件分段与请求不一致。')
        }
        if (response.contentLength !== null && response.contentLength !== end - offset + 1) {
          response.body.destroy()
          throw new AppError(502, 'job_source_integrity', '岗位来源文件大小与发布方清单不一致。')
        }
        for await (const chunk of response.body) {
          signal.throwIfAborted()
          if (offset + chunk.length > end + 1) throw new AppError(502, 'job_source_size', '岗位来源超过声明的分段长度。')
          for (let pos = 0; pos < chunk.length;) {
            const { bytesWritten } = await file.write(chunk, pos, chunk.length - pos, offset)
            if (!bytesWritten) throw new Error('job_source_cache_write')
            pos += bytesWritten
            offset += bytesWritten
          }
        }
        if (offset !== end + 1) throw new AppError(502, 'job_source_interrupted', '岗位来源传输被中断，内容未确认完整。')
        return offset
      } catch (error) {
        signal.throwIfAborted()
        if (attempt >= 2 || offset > end || !transient.has((error as NodeJS.ErrnoException).code ?? '')) throw error
        await delay(500 * (attempt + 1), undefined, { signal })
      }
    }
  }
  try {
    let next = await part(0)
    const worker = async () => {
      while (next < size) {
        const start = next
        next += chunkBytes
        try { await part(start) } catch (error) { stop.abort(error); throw error }
      }
    }
    // Wait for sibling writers to stop before closing or removing the file.
    await Promise.allSettled([worker(), worker(), worker()])
    signal.throwIfAborted()
  } finally { await file.close() }
}

/** Cache is optional acceleration: a clean checkout always downloads and verifies its own file. */
export async function verifiedSourceFile(slice: StapplySlice, metadata: CacheMetadata, signal: AbortSignal, http: SourceHttp, directory = opportunitySourceCacheDirectory): Promise<string> {
  const policy = stapplyPolicies[slice]
  if (metadata.size_bytes > policy.maxBytes || metadata.size_bytes < 1 || !/^[a-f0-9]{64}$/.test(metadata.sha256)) throw new AppError(502, 'job_source_cache_metadata', '岗位分源超过该来源的独立缓存预算。')
  await mkdir(directory, { recursive: true, mode: 0o700 })
  const name = `${slice}-${metadata.sha256}.csv`, target = join(directory, name)
  if (await fileMatches(target, metadata, signal)) { await chmod(target, 0o600); await prunePrevious(slice, name, directory); return target }
  const partial = `${target}.partial-${randomUUID()}`
  try {
    await downloadSnapshot(partial, metadata, http, policy.timeoutMs, signal)
    if (!await fileMatches(partial, metadata, signal)) throw new AppError(502, 'job_source_integrity', '岗位快照大小或摘要不匹配，临时文件已丢弃。')
    signal.throwIfAborted()
    await rename(partial, target)
    await prunePrevious(slice, name, directory)
    return target
  } finally { await rm(partial, { force: true }) }
}
