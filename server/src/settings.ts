import type { PoolClient } from 'pg'
import type { Preferences, Provider, ProviderDefinition, Settings } from '../../shared/contracts.js'
import { providerEndpoint } from '../../shared/provider-endpoints.js'
import { pool, transaction } from './db.js'
import { config } from './config.js'
import { seal, unseal } from './crypto.js'
import { AppError, conflict, notFound } from './errors.js'
import { connectionModel, providerPresets, selectedModel } from './providers.js'
import { providerFetch, validateProviderUrl } from './provider-transport.js'
import { providerResponseError } from './provider-errors.js'
import {
  creationFingerprint, customProviderId, decodeProviderConfig, encodeProviderConfig, isCustomProvider,
  mergeProviderUpdate, normalizeDefinition, optionalApiKey, unavailableConfiguration, providerDefinitionSchema,
  type CustomProviderCreate, type CustomProviderUpdate, type ProviderConfig, type ProviderDiscovery,
} from './provider-config.js'

const encryptionKey = Buffer.from(config.APP_ENCRYPTION_KEY, 'hex')
interface CredentialRow { provider: string; revision: number; enabled: boolean; ciphertext: string | null; updated_at: Date; tested_at: Date | null }
interface PreferenceRow { provider_id: string; model_id: string; allow_ai: boolean; daily_limit: number; revision: number }
interface Connection { definition: ProviderDefinition; apiKey?: string; revision: number; row?: CredentialRow }

export async function ensurePreferences(owner: string) {
  await pool.query('INSERT INTO job_assistant.preferences(owner) VALUES($1) ON CONFLICT DO NOTHING', [owner])
}
export function preferenceView(row: PreferenceRow): Preferences {
  return { providerId: row.provider_id, modelId: row.model_id, allowAi: row.allow_ai, dailyLimit: row.daily_limit, revision: row.revision }
}
export async function getPreferences(owner: string): Promise<Preferences> {
  await ensurePreferences(owner)
  return preferenceView((await pool.query<PreferenceRow>('SELECT * FROM job_assistant.preferences WHERE owner=$1', [owner])).rows[0]!)
}

function officialDefinition(id: string): ProviderDefinition {
  const preset = providerPresets.find(item => item.id === id)
  if (!preset) throw new AppError(422, 'invalid_provider', '请选择已保存的连接或预设服务商。')
  return { name: preset.name, baseUrl: preset.baseUrl, api: preset.api, models: preset.models,
    ...(['deepseek', 'openai', 'anthropic'].includes(id) ? { templateId: id as 'deepseek' | 'openai' | 'anthropic' } : {}) }
}

function decryptRow(owner: string, row: CredentialRow): string {
  if (!row.ciphertext) throw unavailableConfiguration()
  try { return unseal(encryptionKey, owner, row.provider, row.revision, row.ciphertext) }
  catch { throw unavailableConfiguration() }
}

function customConfig(owner: string, id: string, row?: CredentialRow): ProviderConfig {
  if (!row) throw notFound()
  if (!isCustomProvider(id) || !row.ciphertext) throw new AppError(409, 'provider_removed', '该连接已删除，请重新添加连接。')
  return decodeProviderConfig(decryptRow(owner, row))
}

function connection(owner: string, id: string, row?: CredentialRow): Connection {
  if (isCustomProvider(id)) {
    const value = customConfig(owner, id, row)
    const { apiKey, creationFingerprint: _receipt, ...definition } = value
    return { definition, apiKey: row?.enabled ? apiKey : undefined, revision: row!.revision, row }
  }
  const definition = officialDefinition(id)
  const key = row?.enabled && row.ciphertext ? optionalApiKey(decryptRow(owner, row)) : undefined
  return { definition, apiKey: key, revision: row?.revision ?? 0, row }
}

function providerView(owner: string, id: string, row?: CredentialRow): Provider {
  const custom = isCustomProvider(id)
  const definition = custom ? customConfig(owner, id, row) : officialDefinition(id)
  const { apiKey: _key, creationFingerprint: _receipt, ...publicDefinition } = definition as ProviderConfig
  const configured = !!row?.enabled && !!row.ciphertext && (!custom || !!(definition as ProviderConfig).apiKey)
  return { ...publicDefinition, id, api: publicDefinition.api, custom, configured,
    enabled: row?.enabled ?? false, revision: row?.revision ?? 0,
    updatedAt: row?.updated_at.toISOString() ?? null, testedAt: row?.tested_at?.toISOString() ?? null }
}

async function rowFor(owner: string, id: string): Promise<CredentialRow | undefined> {
  return (await pool.query<CredentialRow>('SELECT * FROM job_assistant.credentials WHERE owner=$1 AND provider=$2', [owner, id])).rows[0]
}

export async function getSettings(owner: string): Promise<Settings> {
  const preferences = await getPreferences(owner)
  const rows = (await pool.query<CredentialRow>('SELECT * FROM job_assistant.credentials WHERE owner=$1', [owner])).rows
  const usage = await pool.query<{ requests: number }>("SELECT requests FROM job_assistant.usage WHERE owner=$1 AND day=(now() AT TIME ZONE 'UTC')::date", [owner])
  const requests = usage.rows[0]?.requests ?? 0
  const providers = providerPresets.map(item => providerView(owner, item.id, rows.find(row => row.provider === item.id)))
  providers.push(...rows.filter(row => isCustomProvider(row.provider) && row.ciphertext).map(row => providerView(owner, row.provider, row)))
  return { providers, preferences, usage: { requests, remaining: Math.max(0, preferences.dailyLimit - requests) } }
}

async function mutateConnection<T>(owner: string, id: string, work: (db: PoolClient, current?: CredentialRow) => Promise<T>): Promise<T> {
  await ensurePreferences(owner)
  return transaction(async db => {
    await db.query('SELECT owner FROM job_assistant.preferences WHERE owner=$1 FOR UPDATE', [owner])
    const current = (await db.query<CredentialRow>('SELECT * FROM job_assistant.credentials WHERE owner=$1 AND provider=$2', [owner, id])).rows[0]
    return work(db, current)
  })
}

async function storeConnection(db: PoolClient, owner: string, id: string, revision: number, plain: string | null, enabled: boolean): Promise<CredentialRow> {
  const ciphertext = plain === null ? null : seal(encryptionKey, owner, id, revision, plain)
  return (await db.query<CredentialRow>(`INSERT INTO job_assistant.credentials(owner,provider,revision,enabled,ciphertext) VALUES($1,$2,$3,$4,$5)
    ON CONFLICT(owner,provider) DO UPDATE SET revision=$3,enabled=$4,ciphertext=$5,updated_at=now(),tested_at=NULL RETURNING *`, [owner, id, revision, enabled, ciphertext])).rows[0]!
}

function validatedDefinition(input: ProviderDefinition): ProviderDefinition {
  const definition = normalizeDefinition(input)
  definition.baseUrl = validateProviderUrl(input.baseUrl).href.replace(/\/+$/, '')
  return definition
}

export async function createCustomProvider(owner: string, body: CustomProviderCreate): Promise<Provider> {
  const { clientId, apiKey: rawKey, ...value } = body
  const id = customProviderId(clientId)
  const definition = validatedDefinition(value)
  const apiKey = optionalApiKey(rawKey)
  const fingerprint = creationFingerprint(definition, apiKey)
  return mutateConnection(owner, id, async (db, current) => {
    if (current) {
      if (current.revision === 1 && current.ciphertext && customConfig(owner, id, current).creationFingerprint === fingerprint) return providerView(owner, id, current)
      throw conflict()
    }
    const row = await storeConnection(db, owner, id, 1, encodeProviderConfig({ ...definition, ...(apiKey ? { apiKey } : {}), creationFingerprint: fingerprint }), !!apiKey)
    return providerView(owner, id, row)
  })
}

export async function updateCustomProvider(owner: string, id: string, body: CustomProviderUpdate): Promise<Provider> {
  if (!isCustomProvider(id)) throw notFound()
  const { expectedRevision, apiKey, ...value } = body
  const definition = validatedDefinition(value)
  return mutateConnection(owner, id, async (db, current) => {
    if (!current || current.revision !== expectedRevision) throw conflict()
    const merged = mergeProviderUpdate(customConfig(owner, id, current), definition, apiKey)
    delete merged.creationFingerprint
    const row = await storeConnection(db, owner, id, expectedRevision + 1, encodeProviderConfig(merged), !!merged.apiKey)
    return providerView(owner, id, row)
  })
}

export async function deleteCustomProvider(owner: string, id: string, expectedRevision: number): Promise<void> {
  if (!isCustomProvider(id)) throw notFound()
  await mutateConnection(owner, id, async (db, current) => {
    if (!current || current.revision !== expectedRevision) throw conflict()
    await storeConnection(db, owner, id, expectedRevision + 1, null, false)
  })
}

export async function putCredential(owner: string, id: string, expectedRevision: number, apiKey: string | null): Promise<Provider> {
  if (!isCustomProvider(id)) officialDefinition(id)
  const key = apiKey === null ? undefined : optionalApiKey(apiKey)
  if (apiKey !== null && !key) throw new AppError(422, 'invalid_key', '请填写新的个人 Key。')
  return mutateConnection(owner, id, async (db, current) => {
    if ((current?.revision ?? 0) !== expectedRevision) throw conflict()
    let plain: string | null = key ?? null
    if (isCustomProvider(id)) {
      const { apiKey: _previous, creationFingerprint: _receipt, ...definition } = customConfig(owner, id, current)
      plain = encodeProviderConfig({ ...definition, ...(key ? { apiKey: key } : {}) })
    }
    const row = await storeConnection(db, owner, id, expectedRevision + 1, plain, !!key)
    return providerView(owner, id, row)
  })
}

export async function describeProvider(owner: string, id: string): Promise<Provider> {
  return providerView(owner, id, await rowFor(owner, id))
}

export async function resolveCredential(owner: string, provider: string, expectedRevision?: number) {
  const row = await rowFor(owner, provider)
  if (expectedRevision !== undefined && (row?.revision ?? 0) !== expectedRevision) throw connectionChanged()
  const selected = connection(owner, provider, row)
  if (!selected.apiKey) throw new AppError(409, 'key_required', '请先在 API Key 页面为该连接填写自己的 Key。')
  return { apiKey: selected.apiKey, revision: selected.revision, definition: selected.definition }
}

export async function resolveProviderModel(owner: string, provider: string, modelId: string, expectedRevision?: number) {
  const credential = await resolveCredential(owner, provider, expectedRevision)
  return { ...credential, model: connectionModel(provider, credential.definition, modelId) }
}

export async function putPreferences(owner: string, expectedRevision: number, value: Omit<Preferences, 'revision'>): Promise<Preferences> {
  await ensurePreferences(owner)
  return transaction(async db => {
    await db.query('SELECT owner FROM job_assistant.preferences WHERE owner=$1 FOR UPDATE', [owner])
    if (isCustomProvider(value.providerId)) {
      const row = (await db.query<CredentialRow>('SELECT * FROM job_assistant.credentials WHERE owner=$1 AND provider=$2', [owner, value.providerId])).rows[0]
      connectionModel(value.providerId, customConfig(owner, value.providerId, row), value.modelId)
    } else selectedModel(value.providerId, value.modelId)
    const result = await db.query<PreferenceRow>(`UPDATE job_assistant.preferences SET provider_id=$3,model_id=$4,allow_ai=$5,daily_limit=$6,revision=revision+1
      WHERE owner=$1 AND revision=$2 RETURNING *`, [owner, expectedRevision, value.providerId, value.modelId, value.allowAi, value.dailyLimit])
    if (!result.rows[0]) throw conflict()
    return preferenceView(result.rows[0])
  })
}

export async function reserveRequest(owner: string, requirePermission = true) {
  await ensurePreferences(owner)
  await transaction(async db => {
    const current = (await db.query<PreferenceRow>('SELECT * FROM job_assistant.preferences WHERE owner=$1 FOR UPDATE', [owner])).rows[0]!
    if (requirePermission && !current.allow_ai) throw new AppError(409, 'permission_required', '请先在 API Key 页面允许 AI 处理你确认的资料。')
    const row = await db.query(`INSERT INTO job_assistant.usage(owner,day,requests) SELECT $1,(now() AT TIME ZONE 'UTC')::date,1 WHERE $2>0
      ON CONFLICT(owner,day) DO UPDATE SET requests=job_assistant.usage.requests+1 WHERE job_assistant.usage.requests<$2 RETURNING requests`, [owner, current.daily_limit])
    if (!row.rowCount) throw new AppError(429, 'daily_limit', '已达到今日请求上限，请在设置里调整后再试。')
  })
}

export async function discoverProviderModels(owner: string, body: ProviderDiscovery): Promise<{ models: { id: string; name: string }[] }> {
  const parsed = providerDefinitionSchema.pick({ baseUrl: true, api: true }).safeParse({ baseUrl: body.baseUrl, api: body.api })
  if (!parsed.success) throw new AppError(422, 'invalid_provider_config', '请核对请求地址与 API 协议。')
  const requested = { ...parsed.data, baseUrl: validateProviderUrl(parsed.data.baseUrl).href.replace(/\/+$/, '') }
  let apiKey = optionalApiKey(body.apiKey)
  if (body.providerId) {
    const row = await rowFor(owner, body.providerId)
    if (body.expectedRevision === undefined || (row?.revision ?? 0) !== body.expectedRevision) throw connectionChanged()
    const saved = connection(owner, body.providerId, row)
    if (!apiKey && saved.apiKey) {
      if (saved.definition.baseUrl !== requested.baseUrl || saved.definition.api !== requested.api) throw new AppError(422, 'new_key_required', '读取新地址的模型前，请重新填写发给该目标的 Key。')
      apiKey = saved.apiKey
    }
  }
  const headers: Record<string, string> = { Accept: 'application/json' }
  if (requested.api === 'anthropic-messages') {
    headers['anthropic-version'] = '2023-06-01'
    if (apiKey) headers['x-api-key'] = apiKey
  } else if (apiKey) headers.Authorization = `Bearer ${apiKey}`
  try {
    const response = await providerFetch(providerEndpoint(requested.baseUrl, requested.api, 'models'), { method: 'GET', headers, redirect: 'error', signal: AbortSignal.timeout(15_000) })
    if (!response.ok) throw await providerResponseError(response, requested.baseUrl)
    const payload: unknown = await response.json()
    return { models: discoveredModels(payload) }
  } catch (error) {
    if (error instanceof AppError && error.code !== 'model_discovery_failed') throw new AppError(error.status, error.code, error.message + ' 也可以手工填写模型名称。')
    throw discoveryFailed()
  } finally { apiKey = undefined }
}

function discoveredModels(payload: unknown): { id: string; name: string }[] {
  if (!payload || typeof payload !== 'object' || !('data' in payload) || !Array.isArray(payload.data) || payload.data.length > 500) throw discoveryFailed()
  const models = new Map<string, { id: string; name: string }>()
  for (const item of payload.data) {
    if (!item || typeof item !== 'object' || !('id' in item) || typeof item.id !== 'string' || !item.id.trim() || item.id.length > 200 || /[\x00-\x1f\x7f]/.test(item.id)) continue
    const label = 'display_name' in item && typeof item.display_name === 'string' ? item.display_name : 'name' in item && typeof item.name === 'string' ? item.name : item.id
    models.set(item.id, { id: item.id, name: label.slice(0, 200) || item.id })
  }
  if (!models.size) throw discoveryFailed()
  return [...models.values()]
}

function connectionChanged(): AppError {
  return new AppError(409, 'key_changed', '连接配置或 Key 已更新、停用或删除，本次操作已停止。请刷新后核对。')
}
function discoveryFailed(): AppError {
  return new AppError(502, 'model_discovery_failed', '未能读取模型目录，请核对地址、协议和 Key；也可以手工填写模型名称。')
}
