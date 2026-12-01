import { createHash } from 'node:crypto'
import { z } from 'zod'
import type { ProviderApi, ProviderDefinition } from '../../shared/contracts.js'
import { AppError } from './errors.js'

export const providerConfigPrefix = '\nnext-chapter-provider/v1\n'
const model = z.object({ id: z.string().trim().min(1).max(200), name: z.string().trim().min(1).max(200) }).strict()
export const providerDefinitionSchema = z.object({
  name: z.string().trim().min(1).max(80), baseUrl: z.string().min(1).max(2048),
  api: z.enum(['openai-completions', 'openai-responses', 'anthropic-messages']),
  models: z.array(model).min(1).max(32), templateId: z.enum(['deepseek', 'openai', 'anthropic']).optional(),
}).strict()
const envelope = providerDefinitionSchema.extend({ apiKey: z.string().optional(), creationFingerprint: z.string().regex(/^[a-f0-9]{64}$/).optional() }).strict()
export interface ProviderConfig extends ProviderDefinition { apiKey?: string; creationFingerprint?: string }
export interface CustomProviderCreate extends ProviderDefinition { clientId: string; apiKey?: string }
export interface CustomProviderUpdate extends ProviderDefinition { expectedRevision: number; apiKey?: string }
export interface ProviderDiscovery { baseUrl: string; api: ProviderApi; apiKey?: string; providerId?: string; expectedRevision?: number }

export function isCustomProvider(id: string): boolean {
  return /^custom-[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/.test(id)
}

export function customProviderId(clientId: string): string {
  const result = z.uuid().safeParse(clientId)
  if (!result.success || /^0{8}-0{4}-0{4}-0{4}-0{12}$/.test(clientId)) throw invalidConfiguration()
  return 'custom-' + result.data.toLowerCase()
}

export function normalizeDefinition(value: ProviderDefinition): ProviderDefinition {
  const result = providerDefinitionSchema.safeParse(value)
  if (!result.success) throw invalidConfiguration()
  if (/[\x00-\x1f\x7f]/.test(result.data.name + result.data.baseUrl.trim()) || result.data.baseUrl.includes('\\')) throw invalidConfiguration()
  let url: URL
  try { url = new URL(result.data.baseUrl.trim()) } catch { throw invalidConfiguration() }
  if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password || url.search || url.hash) throw invalidConfiguration()
  if (result.data.models.some(item => /[\x00-\x1f\x7f]/.test(item.id + item.name)) || new Set(result.data.models.map(item => item.id)).size !== result.data.models.length) throw invalidConfiguration()
  return { ...result.data, baseUrl: url.href.replace(/\/+$/, '') }
}

export function optionalApiKey(value?: string): string | undefined {
  if (value === undefined || value === '') return undefined
  if (!/^[\x21-\x7e]{1,4096}$/.test(value)) throw new AppError(422, 'invalid_key', 'Key 不能包含空白或控制字符，最长 4096 个字符。')
  return value
}

export function encodeProviderConfig(value: ProviderConfig): string {
  const { apiKey, creationFingerprint, ...plain } = value
  const normalized = normalizeDefinition(plain)
  return providerConfigPrefix + JSON.stringify({ ...normalized, ...(optionalApiKey(apiKey) ? { apiKey } : {}), ...(creationFingerprint ? { creationFingerprint } : {}) })
}

export function decodeProviderConfig(plain: string): ProviderConfig {
  if (!plain.startsWith(providerConfigPrefix)) throw unavailableConfiguration()
  let parsed: unknown
  try { parsed = JSON.parse(plain.slice(providerConfigPrefix.length)) } catch { throw unavailableConfiguration() }
  const result = envelope.safeParse(parsed)
  if (!result.success) throw unavailableConfiguration()
  try {
    const { apiKey, creationFingerprint, ...value } = result.data
    return { ...normalizeDefinition(value), ...(optionalApiKey(apiKey) ? { apiKey } : {}), ...(creationFingerprint ? { creationFingerprint } : {}) }
  } catch { throw unavailableConfiguration() }
}

export function creationFingerprint(value: ProviderDefinition, apiKey?: string): string {
  const normalized = normalizeDefinition(value)
  return createHash('sha256').update(JSON.stringify({ name: normalized.name, baseUrl: normalized.baseUrl, api: normalized.api, models: normalized.models, templateId: normalized.templateId ?? null, apiKey: optionalApiKey(apiKey) ?? null })).digest('hex')
}

export function mergeProviderUpdate(current: ProviderConfig, value: ProviderDefinition, apiKey?: string): ProviderConfig {
  const updated = normalizeDefinition(value)
  const replacement = optionalApiKey(apiKey)
  if (current.apiKey && !replacement && (updated.baseUrl !== current.baseUrl || updated.api !== current.api)) {
    throw new AppError(422, 'new_key_required', '修改请求地址或 API 协议时，请重新填写发给新目标的 Key。')
  }
  return { ...updated, ...(replacement || current.apiKey ? { apiKey: replacement ?? current.apiKey } : {}), ...(current.creationFingerprint ? { creationFingerprint: current.creationFingerprint } : {}) }
}

export function unavailableConfiguration(): AppError {
  return new AppError(503, 'provider_unavailable', '连接配置暂时无法读取，请检查加密配置或重新创建连接。')
}
function invalidConfiguration(): AppError {
  return new AppError(422, 'invalid_provider_config', '请核对连接名称、请求地址、API 协议与模型列表。')
}
