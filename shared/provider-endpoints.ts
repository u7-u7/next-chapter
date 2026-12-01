import type { ProviderApi } from './contracts.js'

export const providerApis: { id: ProviderApi; name: string }[] = [
  { id: 'openai-completions', name: 'OpenAI 兼容 · Chat Completions' },
  { id: 'openai-responses', name: 'OpenAI · Responses' },
  { id: 'anthropic-messages', name: 'Anthropic · Messages' },
]
export function providerEndpoint(baseUrl: string, api: ProviderApi, operation: 'models' | 'inference'): string {
  const base = baseUrl.trim().replace(/\/+$/, '')
  if (operation === 'models') return `${base}${api === 'anthropic-messages' ? '/v1' : ''}/models`
  return `${base}/${api === 'anthropic-messages' ? 'v1/messages' : api === 'openai-responses' ? 'responses' : 'chat/completions'}`
}
