import { lookup } from 'node:dns/promises'
import { isIP } from 'node:net'
import http from 'node:http'
import https from 'node:https'
import { Readable, Transform } from 'node:stream'
import { createBrotliDecompress, createGunzip, createInflate } from 'node:zlib'
import { AppError } from './errors.js'

export interface ProviderNetworkPolicy {
  allowLoopback?: boolean
  allowPrivateNetwork?: boolean
  maxResponseBytes?: number
  lookup?: (hostname: string) => Promise<{ address: string; family: number }[]>
}
function hostname(value: string) { return value.replace(/^\[|\]$/g, '').replace(/\.$/, '').toLowerCase() }
function deploymentPolicy(): ProviderNetworkPolicy {
  let localOrigin = false
  try { localOrigin = ['127.0.0.1', 'localhost', '::1'].includes(hostname(new URL(process.env.APP_ORIGIN || 'http://127.0.0.1:16200').hostname)) } catch { /* 来源无效时不默认开放内网。 */ }
  const localHost = ['127.0.0.1', 'localhost', '::1'].includes(hostname(process.env.HOST || '127.0.0.1'))
  return { allowLoopback: localOrigin && localHost, allowPrivateNetwork: process.env.CUSTOM_PROVIDER_ALLOW_PRIVATE_NETWORK === 'true' }
}
function ipv4Kind(address: string): 'public' | 'private' | 'loopback' | 'blocked' {
  const [a, b, c] = address.split('.').map(Number)
  if (a === 127) return 'loopback'
  if (a === 0 || a! >= 224 || a === 169 && b === 254 || address === '100.100.100.200') return 'blocked'
  if (a === 10 || a === 172 && b! >= 16 && b! <= 31 || a === 192 && b === 168 || a === 100 && b! >= 64 && b! <= 127) return 'private'
  if (a === 192 && b === 0 || a === 198 && [18, 19].includes(b!) || a === 198 && b === 51 && c === 100 || a === 203 && b === 0 && c === 113) return 'blocked'
  return 'public'
}
function ipv6Words(address: string): number[] {
  let value = address.toLowerCase()
  if (value.includes('.')) {
    const point = value.lastIndexOf(':')
    const bytes = value.slice(point + 1).split('.').map(Number)
    value = `${value.slice(0, point)}:${((bytes[0]! << 8) | bytes[1]!).toString(16)}:${((bytes[2]! << 8) | bytes[3]!).toString(16)}`
  }
  const halves = value.split('::')
  const left = halves[0] ? halves[0].split(':') : []
  const right = halves.length > 1 && halves[1] ? halves[1].split(':') : []
  return [...left, ...Array(Math.max(0, 8 - left.length - right.length)).fill('0'), ...right].map(part => parseInt(part, 16))
}
export function providerAddressAllowed(address: string, policy: ProviderNetworkPolicy = {}): boolean {
  const version = isIP(address)
  if (version === 4) {
    const kind = ipv4Kind(address)
    return kind === 'public' || kind === 'loopback' && !!(policy.allowLoopback || policy.allowPrivateNetwork) || kind === 'private' && !!policy.allowPrivateNetwork
  }
  if (version !== 6) return false
  const words = ipv6Words(address)
  if (words.slice(0, 5).every(part => part === 0) && words[5] === 0xffff) {
    return providerAddressAllowed(`${words[6]! >> 8}.${words[6]! & 255}.${words[7]! >> 8}.${words[7]! & 255}`, policy)
  }
  if (words.slice(0, 7).every(part => part === 0) && words[7] === 1) return !!(policy.allowLoopback || policy.allowPrivateNetwork)
  if ((words[0]! & 0xfe00) === 0xfc00) return !!policy.allowPrivateNetwork
  if ((words[0]! & 0xe000) !== 0x2000 || words[0] === 0x2002 || words[0] === 0x2001 && [0, 0xdb8].includes(words[1]!)) return false
  return true
}
export function validateProviderUrl(raw: string, policy = deploymentPolicy()): URL {
  let url: URL
  try { url = new URL(raw.trim()) } catch { throw new AppError(422, 'invalid_provider_url', '请填写完整的 http:// 或 https:// API 地址。') }
  if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password || url.search || url.hash || raw.includes('\\') || raw.length > 2000 || url.port === '0') {
    throw new AppError(422, 'invalid_provider_url', 'API 地址不能带账号、密码、查询参数或片段；请填写服务商的 Base URL。')
  }
  const host = hostname(url.hostname)
  const literal = isIP(host)
  const loopbackName = host === 'localhost' || host.endsWith('.localhost')
  if (literal && !providerAddressAllowed(host, policy) || loopbackName && !(policy.allowLoopback || policy.allowPrivateNetwork)) {
    throw new AppError(422, 'provider_address_blocked', '这个地址不在允许的模型服务范围内；内网服务需部署方明确允许。')
  }
  if (url.protocol === 'http:' && !policy.allowPrivateNetwork && !(policy.allowLoopback && (loopbackName || literal && ipv4Kind(host) === 'loopback' || host === '::1'))) {
    throw new AppError(422, 'provider_https_required', '公网模型服务请使用 HTTPS；HTTP 仅用于部署允许的本机或内网服务。')
  }
  return url
}
async function resolveDestination(url: URL, policy: ProviderNetworkPolicy, signal: AbortSignal) {
  const host = hostname(url.hostname)
  const addresses = isIP(host) ? [{ address: host, family: isIP(host) }] : await resolveHost(host, policy, signal)
  if (!addresses.length || addresses.length > 64 || addresses.some(item => !providerAddressAllowed(item.address, policy))) {
    throw new AppError(422, 'provider_address_blocked', 'API 地址解析到了不允许的网络位置，请检查地址或联系部署方。')
  }
  const target = addresses.find(item => item.family === 4) ?? addresses[0]!
  if (url.protocol === 'http:' && providerAddressAllowed(target.address)) throw new AppError(422, 'provider_https_required', '公网模型服务请使用 HTTPS。')
  return target
}
async function resolveHost(host: string, policy: ProviderNetworkPolicy, signal: AbortSignal) {
  let timer: ReturnType<typeof setTimeout> | undefined
  let abort = () => {}
  const stopped = new Promise<never>((_resolve, reject) => {
    abort = () => reject(new DOMException('Provider request aborted', 'AbortError'))
    signal.addEventListener('abort', abort, { once: true })
    timer = setTimeout(() => reject(new AppError(504, 'provider_dns_timeout', '解析模型服务地址超时，请稍后重试。')), 5000)
    if (signal.aborted) abort()
  })
  try { return await Promise.race([(policy.lookup ?? (name => lookup(name, { all: true, verbatim: true })))(host), stopped]) }
  finally { if (timer) clearTimeout(timer); signal.removeEventListener('abort', abort) }
}
function boundedBody(input: Readable, limit: number) {
  let bytes = 0
  const bounded = new Transform({ transform(chunk: Buffer, _encoding, done) {
    bytes += chunk.length
    done(bytes > limit ? new AppError(502, 'provider_response_limit', '服务商返回内容过大，本次请求已停止。') : null, chunk)
  } })
  input.on('error', error => bounded.destroy(error))
  bounded.on('close', () => { if (!input.destroyed) input.destroy() })
  return input.pipe(bounded)
}
async function send(request: Request, url: URL, target: { address: string; family: number }, limit: number): Promise<Response> {
  return new Promise((resolve, reject) => {
    const headers = Object.fromEntries(request.headers)
    for (const key of ['host', 'cookie', 'connection', 'proxy-authorization', 'accept-encoding']) delete headers[key]
    headers['accept-encoding'] = 'identity'
    const outgoing = (url.protocol === 'https:' ? https : http).request(url, {
      method: request.method, headers, family: target.family, agent: false,
      // 连接使用已校验地址，TLS/SNI 与 Host 仍保留原域名，避免第二次 DNS 解析。
      lookup: (_name, _options, callback) => callback(null, target.address, target.family),
    })
    const abort = () => outgoing.destroy(new DOMException('Provider request aborted', 'AbortError'))
    const cleanup = () => request.signal.removeEventListener('abort', abort)
    outgoing.on('error', error => { cleanup(); reject(error) })
    outgoing.on('upgrade', (_response, socket) => { socket.destroy(); cleanup(); reject(new AppError(422, 'provider_upgrade_blocked', '请选择标准 HTTP API 地址，本连接不使用 WebSocket。')) })
    outgoing.setTimeout(90_000, () => outgoing.destroy(new AppError(504, 'provider_timeout', '连接服务商超时，请稍后重试。')))
    request.signal.addEventListener('abort', abort, { once: true })
    outgoing.on('response', incoming => {
      const status = incoming.statusCode ?? 502
      if (status >= 300 && status < 400) {
        incoming.destroy(); outgoing.destroy(); cleanup()
        reject(new AppError(422, 'provider_redirect_blocked', 'API 地址发生跳转，请填写最终的服务地址后重试。'))
        return
      }
      const responseHeaders = new Headers()
      for (const [key, value] of Object.entries(incoming.headers)) if (value !== undefined) responseHeaders.set(key, Array.isArray(value) ? value.join(', ') : value)
      let body: Readable = incoming
      const encoding = incoming.headers['content-encoding']
      const decoder = encoding === 'gzip' ? createGunzip() : encoding === 'deflate' ? createInflate() : encoding === 'br' ? createBrotliDecompress() : undefined
      if (decoder) { incoming.on('error', error => decoder.destroy(error)); body = incoming.pipe(decoder); responseHeaders.delete('content-encoding'); responseHeaders.delete('content-length') }
      const bounded = boundedBody(body, limit)
      bounded.on('end', cleanup); bounded.on('close', () => { cleanup(); incoming.destroy(); outgoing.destroy() })
      const empty = [204, 205, 304].includes(status) || request.method === 'HEAD'
      if (empty) bounded.resume()
      try { resolve(new Response(empty ? null : Readable.toWeb(bounded) as ReadableStream<Uint8Array>, { status, statusText: incoming.statusMessage, headers: responseHeaders })) }
      catch (error) { bounded.destroy(); cleanup(); reject(error) }
    })
    if (request.signal.aborted) { abort(); return }
    if (request.body) {
      const body = Readable.fromWeb(request.body as import('node:stream/web').ReadableStream<Uint8Array>)
      body.on('error', error => outgoing.destroy(error)); body.pipe(outgoing)
    } else outgoing.end()
  })
}
export function createProviderFetch(policy: ProviderNetworkPolicy = {}): typeof fetch {
  return async (input, init) => {
    const request = new Request(input, init)
    request.signal.throwIfAborted()
    const url = new URL(request.url)
    const validationUrl = new URL(url)
    // Pi 的 Anthropic beta client 会添加这个固定标志；配置中的 Base URL 仍禁止参数。
    if (request.method === 'POST' && url.pathname.endsWith('/v1/messages') && url.searchParams.size === 1 && url.searchParams.get('beta') === 'true') validationUrl.search = ''
    validateProviderUrl(validationUrl.href, policy)
    const target = await resolveDestination(url, policy, request.signal)
    request.signal.throwIfAborted()
    return send(request, url, target, policy.maxResponseBytes ?? 4 * 1024 * 1024)
  }
}
export const providerFetch: typeof fetch = (input, init) => createProviderFetch(deploymentPolicy())(input, init)
