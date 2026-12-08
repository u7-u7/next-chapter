import { createModels, createProvider, envApiKeyAuth, hasApi, type Api, type Model } from '@earendil-works/pi-ai'
import { openAICompletionsApi } from '@earendil-works/pi-ai/api/openai-completions.lazy'
import { openAIResponsesApi } from '@earendil-works/pi-ai/api/openai-responses.lazy'
import { anthropicMessagesApi } from '@earendil-works/pi-ai/api/anthropic-messages.lazy'
import { deepseekProvider } from '@earendil-works/pi-ai/providers/deepseek'
import { openaiProvider } from '@earendil-works/pi-ai/providers/openai'
import { anthropicProvider } from '@earendil-works/pi-ai/providers/anthropic'
import { zaiProvider } from '@earendil-works/pi-ai/providers/zai'
import { AppError } from './errors.js'
import type { ProviderApi, ProviderDefinition } from '../../shared/contracts.js'
import { isCustomProvider } from './provider-config.js'

const protocolDrivers = { 'openai-completions': openAICompletionsApi, 'openai-responses': openAIResponsesApi, 'anthropic-messages': anthropicMessagesApi }
export function modelCollection(customModel?: Model<Api>) {
  const models = createModels({ identity: { attribution: null, userAgent: { custom: 'next-chapter/0.1' } } })
  for (const provider of [deepseekProvider(), openaiProvider(), anthropicProvider(), zaiProvider()]) models.setProvider(provider)
  if (customModel && isCustomProvider(customModel.provider)) {
    const api = customModel.api as ProviderApi
    if (!protocolDrivers[api]) throw new AppError(422, 'invalid_provider_api', '该连接的 API 协议暂不支持。')
    models.setProvider(createProvider({ id: customModel.provider, baseUrl: customModel.baseUrl,
      auth: { apiKey: envApiKeyAuth('Personal connection Key', []) }, models: [customModel], api: protocolDrivers[api]() }))
  }
  return models
}
const catalog = modelCollection()
const choices: Record<string, string[]> = {
  deepseek: ['deepseek-flash', 'deepseek-v4-pro'],
  openai: ['gpt-4.1-mini', 'gpt-4.1', 'gpt-5-mini'],
  anthropic: ['claude-sonnet-4-6', 'claude-haiku-4-5'],
}
export const providerPresets = ['deepseek', 'openai', 'anthropic'].map(id => {
  const definition = catalog.getProvider(id)!
  const api = ({ deepseek: 'openai-completions', openai: 'openai-responses', anthropic: 'anthropic-messages' } as const)[id as 'deepseek' | 'openai' | 'anthropic']
  return { id, name: definition.name, baseUrl: definition.baseUrl || '', api, custom: false, models: choices[id]!.flatMap(name => {
    const model = catalog.getModel(id, name)
    return model ? [{ id: model.id, name: model.name }] : []
  }) }
})
export function selectedModel(providerId: string, modelId: string) {
  if (!providerPresets.some(provider => provider.id === providerId && provider.models.some(model => model.id === modelId))) {
    throw new AppError(422, 'invalid_model', '请选择预设服务商中的模型。')
  }
  return modelCollection().getModel(providerId, modelId)!
}

export function connectionModel(providerId: string, definition: ProviderDefinition, modelId: string): Model<Api> {
  if (!isCustomProvider(providerId)) return selectedModel(providerId, modelId)
  const listed = definition.models.find(model => model.id === modelId)
  if (!listed) throw new AppError(422, 'invalid_model', '请选择该连接中已保存的模型。')
  // Reuse model capabilities only; the user's destination and Key stay separate
  // from the SDK's Coding Plan endpoint and environment credentials.
  const glm = new URL(definition.baseUrl).hostname === 'open.bigmodel.cn' && definition.api === 'openai-completions'
  const candidate = definition.templateId ? catalog.getModel(definition.templateId, modelId) : glm ? catalog.getModel('zai', modelId) : undefined
  const known = candidate?.api === definition.api ? candidate : undefined
  // The SDK requires rates; zeros are internal placeholders for unknown custom
  // pricing. The app exposes token usage only, never these estimated costs.
  const base = { id: listed.id, name: listed.name, provider: providerId, baseUrl: definition.baseUrl,
    input: ['text'] as const, reasoning: known?.reasoning ?? false, contextWindow: known?.contextWindow ?? 32768,
    maxTokens: known?.maxTokens ?? 4096, cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
    ...(known?.thinkingLevelMap ? { thinkingLevelMap: structuredClone(known.thinkingLevelMap) } : {}) }
  const input: ('text' | 'image')[] = [...base.input]
  if (definition.api === 'openai-completions') {
    const inherited = known && hasApi(known, 'openai-completions') ? structuredClone(known.compat) : undefined
    return { ...base, input, api: definition.api, compat: { maxTokensField: 'max_tokens', supportsStore: false, ...inherited } }
  }
  if (definition.api === 'openai-responses') {
    const compat = known && hasApi(known, 'openai-responses') ? structuredClone(known.compat) : undefined
    return { ...base, input, api: definition.api, ...(compat ? { compat } : {}) }
  }
  const compat = known && hasApi(known, 'anthropic-messages') ? structuredClone(known.compat) : undefined
  return { ...base, input, api: definition.api, ...(compat ? { compat } : {}) }
}
