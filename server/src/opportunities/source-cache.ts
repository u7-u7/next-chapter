import { createHash, randomUUID } from 'node:crypto'
import { createReadStream, createWriteStream } from 'node:fs'
import { chmod, mkdir, readdir, rename, rm, stat } from 'node:fs/promises'
import { resolve, join } from 'node:path'
import { Transform } from 'node:stream'
import { pipeline } from 'node:stream/promises'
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

/** Cache is optional acceleration: a clean checkout always downloads and verifies its own file. */
export async function verifiedSourceFile(slice: StapplySlice, metadata: CacheMetadata, signal: AbortSignal, http: SourceHttp, directory = opportunitySourceCacheDirectory): Promise<string> {
  const policy = stapplyPolicies[slice]
  if (metadata.size_bytes > policy.maxBytes || metadata.size_bytes < 1 || !/^[a-f0-9]{64}$/.test(metadata.sha256)) throw new AppError(502, 'job_source_cache_metadata', '岗位分源超过该来源的独立缓存预算。')
  await mkdir(directory, { recursive: true, mode: 0o700 })
  const name = `${slice}-${metadata.sha256}.csv`, target = join(directory, name)
  if (await fileMatches(target, metadata, signal)) { await chmod(target, 0o600); await prunePrevious(slice, name, directory); return target }
  const partial = `${target}.partial-${randomUUID()}`
  try {
    const response = await http(metadata.csv, { signal, maxBytes: policy.maxBytes, timeoutMs: policy.timeoutMs })
    if (response.contentLength !== null && response.contentLength !== metadata.size_bytes) { response.body.destroy(); throw new AppError(502, 'job_source_integrity', '岗位来源文件大小与发布方清单不一致。') }
    let bytes = 0
    const hash = createHash('sha256')
    const inspect = new Transform({ transform(chunk: Buffer, _encoding, done) {
      bytes += chunk.length
      if (bytes > metadata.size_bytes || bytes > policy.maxBytes) { done(new AppError(502, 'job_source_size', '岗位来源超过已声明大小或独立读取上限。')); return }
      hash.update(chunk); done(null, chunk)
    } })
    await pipeline(response.body, inspect, createWriteStream(partial, { flags: 'wx', mode: 0o600 }), { signal })
    if (bytes !== metadata.size_bytes || hash.digest('hex') !== metadata.sha256) throw new AppError(502, 'job_source_integrity', '岗位快照大小或摘要不匹配，临时文件已丢弃。')
    signal.throwIfAborted()
    await rename(partial, target)
    await prunePrevious(slice, name, directory)
    return target
  } finally { await rm(partial, { force: true }) }
}
