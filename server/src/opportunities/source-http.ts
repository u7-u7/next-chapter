import { lookup } from 'node:dns/promises'
import https from 'node:https'
import { Readable, Transform } from 'node:stream'
import { setTimeout as delay } from 'node:timers/promises'
import { AppError } from '../errors.js'
import { providerAddressAllowed } from '../provider-transport.js'
import { employerEndpointAllowed, sourceResponseLimit, stapplyPolicies } from './source-policy.js'

const slices = new Set(Object.keys(stapplyPolicies))
export interface SourceHttpOptions { signal: AbortSignal; maxBytes: number; timeoutMs?: number; range?: { start: number; end: number } }
export interface SourceResponse { body: Readable; status: number; contentLength: number | null; contentRange?: string }
export type SourceHttp = (url: string, options: SourceHttpOptions) => Promise<SourceResponse>

/** Only registered employer/data endpoints are allowed; callers cannot turn this into a URL proxy. */
export function validateSourceUrl(raw: string): URL {
  let url: URL
  try { url = new URL(raw) } catch { throw new AppError(502, 'job_source_url', '岗位来源地址不符合已注册配置。') }
  if (url.protocol !== 'https:' || url.username || url.password || url.hash || url.port && url.port !== '443' || /[\\\x00-\x20\x7f]/.test(raw)) throw new AppError(502, 'job_source_url', '岗位来源地址不符合已注册配置。')
  const csv = /^\/jobs\/v1\/([^/]+)\/jobs\.csv$/.exec(url.pathname)
  const storage = url.hostname === 'storage.stapply.ai' && !url.search && (url.pathname === '/jobs/v1/manifest.json' || url.pathname === '/jobs/v1/moka/companies.csv' || !!csv && slices.has(csv[1] ?? ''))
  const tencent = url.hostname === 'careers.tencent.com' && url.pathname === '/tencentcareer/api/post/Query' && raw.length <= 3000
  if (!storage && !tencent && !employerEndpointAllowed(raw)) throw new AppError(502, 'job_source_url', '岗位来源地址不在已注册的公开接口中。')
  return url
}

const resolveAll = (host: string) => lookup(host, { all: true, verbatim: true })
export async function publicAddress(url: URL, signal: AbortSignal, resolve = resolveAll) {
  signal.throwIfAborted()
  let abort = () => {}
  const stopped = new Promise<never>((_resolve, reject) => {
    abort = () => reject(signal.reason)
    if (signal.aborted) abort()
    else signal.addEventListener('abort', abort, { once: true })
  })
  // Retry only DNS, before opening a socket. Reject each mixed or non-public answer in full.
  try {
    for (const wait of [0, 500, 2000, 6000]) {
      if (wait) await delay(wait, undefined, { signal })
      const addresses = await Promise.race([resolve(url.hostname), stopped]).catch(error => {
        if (signal.aborted || !['EAI_AGAIN', 'ENOTFOUND'].includes(error?.code)) throw error
        return []
      })
      if (addresses.length && addresses.every(item => providerAddressAllowed(item.address))) {
        return addresses.find(item => item.family === 4) ?? addresses[0]!
      }
    }
    throw new AppError(502, 'job_source_address', '未能解析到可用的公网地址，请检查 DNS 或代理设置。')
  } finally { signal.removeEventListener('abort', abort) }
}

export const sourceHttp: SourceHttp = async (raw, options) => {
  const url = validateSourceUrl(raw)
  const maxBytes = Math.min(options.maxBytes, sourceResponseLimit(url))
  const signal = AbortSignal.any([options.signal, AbortSignal.timeout(options.timeoutMs ?? 90_000)])
  const address = await publicAddress(url, signal)
  signal.throwIfAborted()
  return new Promise((resolve, reject) => {
    const range = options.range
    const request = https.request(url, { method: 'GET', agent: false, family: address.family, headers: {
      'User-Agent': 'NextChapter-PublicJobDirectory/0.1', Accept: 'application/json,text/csv,text/plain', 'Accept-Encoding': 'identity',
      ...(range ? { Range: `bytes=${range.start}-${range.end}` } : {}),
    }, lookup: (_host, _settings, callback) => callback(null, address.address, address.family) })
    let body: Transform | undefined
    const abort = () => { const error = signal.reason instanceof Error ? signal.reason : new DOMException('岗位来源读取已取消。', 'AbortError'); body?.destroy(error); request.destroy(error) }
    const cleanup = () => signal.removeEventListener('abort', abort)
    request.on('error', error => { cleanup(); reject(error) })
    signal.addEventListener('abort', abort, { once: true })
    request.setTimeout(20_000, () => request.destroy(new AppError(504, 'job_source_timeout', '岗位来源长时间没有响应，请稍后重试。')))
    request.on('response', response => {
      const status = response.statusCode ?? 502
      const length = response.headers['content-length'] ? Number(response.headers['content-length']) : null
      const encoding = response.headers['content-encoding']
      if (status < 200 || status >= 300 || encoding && encoding !== 'identity' || length !== null && (!Number.isSafeInteger(length) || length > maxBytes)) {
        response.destroy(); request.destroy(); cleanup()
        reject(new AppError(502, status >= 300 && status < 400 ? 'job_source_redirect' : 'job_source_response', status >= 300 && status < 400 ? '岗位来源发生跳转，本次读取已停止。' : '岗位来源响应状态或大小不符合要求。'))
        return
      }
      let bytes = 0
      const bounded = new Transform({ transform(chunk: Buffer, _encoding, done) { bytes += chunk.length; done(bytes > maxBytes ? new AppError(502, 'job_source_size', '岗位来源内容超过本次读取上限。') : null, chunk) } })
      body = bounded
      response.on('error', error => bounded.destroy(error))
      response.on('aborted', () => bounded.destroy(new AppError(502, 'job_source_interrupted', '岗位来源传输被中断，内容未确认完整。')))
      bounded.on('error', () => { response.destroy(); request.destroy() })
      bounded.on('close', () => { cleanup(); response.destroy(); request.destroy() })
      response.pipe(bounded)
      resolve({ body: bounded, status, contentLength: length, contentRange: response.headers['content-range'] })
    })
    if (signal.aborted) abort()
    else request.end()
  })
}

export async function sourceJson<T>(url: string, signal: AbortSignal, http: SourceHttp = sourceHttp, maxBytes = 2 * 1024 * 1024): Promise<T> {
  const response = await http(url, { signal, maxBytes })
  const chunks: Buffer[] = []; let bytes = 0
  for await (const chunk of response.body) {
    signal.throwIfAborted(); bytes += chunk.length
    if (bytes > maxBytes) { response.body.destroy(); throw new AppError(502, 'job_source_size', '岗位来源元数据超过读取上限。') }
    chunks.push(Buffer.from(chunk))
  }
  try { return JSON.parse(Buffer.concat(chunks).toString('utf8')) as T }
  catch { throw new AppError(502, 'job_source_json', '岗位来源没有返回有效 JSON。') }
}
