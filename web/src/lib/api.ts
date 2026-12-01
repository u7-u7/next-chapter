export class ApiError extends Error {
  constructor(public code: string, public status: number, message: string) {
    super(message)
    this.name = 'ApiError'
  }
}
let readScope: () => string = () => ''
export function setScopeReader(reader: () => string) { readScope = reader }

export async function api<T>(path: string, init: RequestInit = {}): Promise<T> {
  const response = await request(path, init)
  if (response.status === 204) return undefined as T
  try { return await response.json() as T }
  catch { throw new ApiError('invalid_response', response.status, '服务返回了无法读取的结果，请重试。') }
}

async function request(path: string, init: RequestInit): Promise<Response> {
  const headers = new Headers(init.headers)
  const scope = readScope()
  if (!path.startsWith('/api/auth/') && scope) headers.set('X-User-Scope', scope)
  if (init.body && !(init.body instanceof FormData) && !headers.has('Content-Type')) headers.set('Content-Type', 'application/json')
  let response: Response
  try { response = await fetch(path, { ...init, headers, credentials: 'include', cache: 'no-store' }) }
  catch (error) {
    if (error instanceof DOMException && error.name === 'AbortError') throw error
    throw new ApiError('network_error', 0, '暂时连接不上服务。你的输入仍保留，请检查连接后重试。')
  }
  if (!path.startsWith('/api/auth/') && scope !== readScope()) throw new ApiError('scope_changed', 409, '账号已变化，旧请求结果不会用于当前空间。')
  if (response.ok) return response
  const payload = await response.json().catch(() => null) as { error?: { code?: unknown; message?: unknown } } | null
  const code = typeof payload?.error?.code === 'string' ? payload.error.code : 'request_failed'
  const message = typeof payload?.error?.message === 'string' ? payload.error.message.slice(0, 500) : '操作尚未完成，请重试。'
  if ((response.status === 401 || code === 'scope_changed') && !path.startsWith('/api/auth/')) window.dispatchEvent(new Event('session-expired'))
  throw new ApiError(code, response.status, message)
}

export function errorMessage(error: unknown): string {
  if (error instanceof ApiError) return error.message
  if (error instanceof DOMException && error.name === 'AbortError') return ''
  return '操作尚未完成，请重试。'
}

export async function downloadFile(path: string, fallback: string, init: RequestInit = {}): Promise<void> {
  const response = await request(path, init)
  const blob = await response.blob()
  const disposition = response.headers.get('Content-Disposition') || ''
  const encoded = disposition.match(/filename\*=UTF-8''([^;]+)/i)?.[1]
  const quoted = disposition.match(/filename="([^"]+)"/)?.[1]
  let filename = quoted || fallback
  if (encoded) { try { filename = decodeURIComponent(encoded) } catch { filename = fallback } }
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url; anchor.download = filename; anchor.click()
  window.setTimeout(() => URL.revokeObjectURL(url), 1000)
}
