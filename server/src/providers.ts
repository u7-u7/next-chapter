import { createModels } from '@earendil-works/pi-ai'
import { deepseekProvider } from '@earendil-works/pi-ai/providers/deepseek'
import { openaiProvider } from '@earendil-works/pi-ai/providers/openai'
import { anthropicProvider } from '@earendil-works/pi-ai/providers/anthropic'
import { AppError } from './errors.js'

export function modelCollection() {
  const models = createModels({ identity: { attribution: null, userAgent: { custom: 'next-chapter/0.1' } } })
  for (const provider of [deepseekProvider(), openaiProvider(), anthropicProvider()]) models.setProvider(provider)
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
  return { id, name: definition.name, baseUrl: definition.baseUrl || '', models: choices[id]!.flatMap(name => {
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
