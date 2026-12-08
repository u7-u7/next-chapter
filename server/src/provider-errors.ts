import { AppError } from './errors.js'

export async function providerResponseError(response: Response, baseUrl: string): Promise<AppError> {
  let code: string | undefined
  if (new URL(baseUrl).hostname === 'open.bigmodel.cn') {
    try {
      const body: unknown = await response.json()
      if (body && typeof body === 'object' && 'error' in body && body.error && typeof body.error === 'object' && 'code' in body.error) {
        code = String(body.error.code)
      }
    } catch { /* Non-JSON error bodies still get a safe HTTP-status explanation. */ }
  } else await response.body?.cancel()
  // Never expose upstream messages: they can contain request data or credentials.
  if (code === '1113' || response.status === 402) return new AppError(502, 'provider_balance', '服务商余额不足或没有可用资源包，请检查通用 API 额度；Coding Plan 套餐与通用 API 分开计费。')
  if (response.status === 401) return new AppError(502, 'provider_auth', '服务商拒绝了 API Key，请检查 Key 是否正确、过期或已撤销。')
  if (response.status === 403) return new AppError(502, 'provider_permission', '该 Key 没有此接口或模型的访问权限，请核对服务商、套餐和模型。')
  if (response.status === 404) return new AppError(502, 'provider_not_found', '服务商未找到该接口或模型，请核对 Base URL、API 协议和模型 ID。')
  if (response.status === 429) return new AppError(502, 'provider_rate_limit', '服务商请求频率或配额已达上限，请检查额度或稍后手动重试。')
  if (response.status >= 500) return new AppError(502, 'provider_service', '模型服务暂时不可用，请稍后手动重试。')
  return new AppError(502, 'provider_request', '服务商未接受请求，请核对 API 协议、模型及支持的参数。')
}
