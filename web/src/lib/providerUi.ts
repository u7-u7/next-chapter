import type { Provider, ProviderApi, ProviderDefinition } from '../../../shared/contracts.js'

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
