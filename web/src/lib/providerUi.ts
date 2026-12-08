import type { Provider, ProviderApi, ProviderDefinition } from '../../../shared/contracts.js'

export const connectionTemplates: Provider[] = [{
  id: 'zhipu-api-template', name: '智谱 GLM · 通用 API', api: 'openai-completions',
  baseUrl: 'https://open.bigmodel.cn/api/paas/v4',
  models: [{ id: 'glm-5.3-flash', name: 'GLM-5.3-Flash' }],
  configured: false, enabled: false, revision: 0, updatedAt: null,
}]

export function connectionUrlGuidance(baseUrl: string, api: ProviderApi): { message: string; suggestedBaseUrl?: string } | null {
  let url: URL
  try { url = new URL(baseUrl) } catch { return null }
  if (url.hostname !== 'open.bigmodel.cn') return null
  const path = url.pathname.replace(/\/+$/, '')
  if (!path && api === 'openai-completions') return {
    message: '这里是智谱网站根地址。通用 API 需要加上 /api/paas/v4。',
    suggestedBaseUrl: 'https://open.bigmodel.cn/api/paas/v4',
  }
  if (path === '/api/anthropic' || path.startsWith('/api/coding/') || path === '/api/v1') return {
    message: '这是智谱 Coding Plan 接口，套餐仅适用于指定编码工具。下一程请使用通用 API 地址与对应额度。',
    ...(api === 'openai-completions' ? { suggestedBaseUrl: 'https://open.bigmodel.cn/api/paas/v4' } : {}),
  }
  if (path === '/api/paas/v4' && api !== 'openai-completions') return { message: '这个智谱地址使用 OpenAI Chat Completions，请核对 API 协议。' }
  return { message: '智谱通用 API 使用独立的 API 额度；CC Switch 中的 Coding Plan 套餐不能直接用于本站。' }
}

export function connectionApi(provider: Provider): ProviderApi {
  return provider.api ?? (provider.id === 'anthropic' ? 'anthropic-messages' : 'openai-completions')
}
export function customConnection(provider: Provider) { return provider.custom === true || provider.id.startsWith('custom-') }
export function connectionBaseUrl(value: string): string | null {
  const input = value.trim()
  if (!input || /[\\\x00-\x1f\x7f]/.test(input)) return null
  try {
    const url = new URL(input)
    if (!['https:', 'http:'].includes(url.protocol) || url.username || url.password || url.search || url.hash) return null
    return url.href.replace(/\/+$/, '')
  } catch { return null }
}
export function publicDefinition(provider: Provider): ProviderDefinition {
  const templateId = provider.templateId ?? (['deepseek', 'openai', 'anthropic'].includes(provider.id) ? provider.id as 'deepseek' | 'openai' | 'anthropic' : undefined)
  return { name: provider.name, baseUrl: provider.baseUrl, api: connectionApi(provider), models: provider.models.map(model => ({ ...model })), ...(templateId ? { templateId } : {}) }
}
export function sameDefinition(a: ProviderDefinition, b: ProviderDefinition) {
  return a.name === b.name && a.baseUrl === b.baseUrl && a.api === b.api && a.templateId === b.templateId && JSON.stringify(a.models) === JSON.stringify(b.models)
}
