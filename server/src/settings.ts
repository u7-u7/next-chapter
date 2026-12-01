import type { Preferences, Provider, Settings } from '../../shared/contracts.js'
import { pool, transaction } from './db.js'
import { config } from './config.js'
import { seal, unseal } from './crypto.js'
import { AppError, conflict } from './errors.js'
import { providerPresets, selectedModel } from './providers.js'

const encryptionKey = Buffer.from(config.APP_ENCRYPTION_KEY, 'hex')
interface CredentialRow { provider: string; revision: number; enabled: boolean; ciphertext: string | null; updated_at: Date; tested_at: Date | null }
interface PreferenceRow { provider_id: string; model_id: string; allow_ai: boolean; daily_limit: number; revision: number }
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
function publicProvider(id: string, row?: CredentialRow): Provider {
  const preset = providerPresets.find(item => item.id === id)
  if (!preset) throw new AppError(422, 'invalid_provider', '请选择列表中的服务商。')
  return { ...preset, configured: !!row?.ciphertext && row.enabled, enabled: row?.enabled ?? false, revision: row?.revision ?? 0, updatedAt: row?.updated_at.toISOString() ?? null, testedAt: row?.tested_at?.toISOString() ?? null }
}
export async function getSettings(owner: string): Promise<Settings> {
  const preferences = await getPreferences(owner)
  const rows = (await pool.query<CredentialRow>('SELECT * FROM job_assistant.credentials WHERE owner=$1', [owner])).rows
  const usage = await pool.query<{ requests: number }>("SELECT requests FROM job_assistant.usage WHERE owner=$1 AND day=(now() AT TIME ZONE 'UTC')::date", [owner])
  const requests = usage.rows[0]?.requests ?? 0
  return { providers: providerPresets.map(item => publicProvider(item.id, rows.find(row => row.provider === item.id))), preferences, usage: { requests, remaining: Math.max(0, preferences.dailyLimit - requests) } }
}
export async function putCredential(owner: string, id: string, expectedRevision: number, apiKey: string | null) {
  publicProvider(id)
  if (apiKey !== null && !/^[\x21-\x7e]{1,4096}$/.test(apiKey)) throw new AppError(422, 'invalid_key', 'Key 不能为空，也不能包含空白或控制字符。')
  await ensurePreferences(owner)
  return transaction(async db => {
    await db.query('SELECT owner FROM job_assistant.preferences WHERE owner=$1 FOR UPDATE', [owner])
    const current = (await db.query<CredentialRow>('SELECT * FROM job_assistant.credentials WHERE owner=$1 AND provider=$2', [owner, id])).rows[0]
    if ((current?.revision ?? 0) !== expectedRevision) throw conflict()
    const revision = expectedRevision + 1
    const ciphertext = apiKey === null ? null : seal(encryptionKey, owner, id, revision, apiKey)
    const result = await db.query<CredentialRow>(`INSERT INTO job_assistant.credentials(owner,provider,revision,enabled,ciphertext) VALUES($1,$2,$3,$4,$5)
      ON CONFLICT(owner,provider) DO UPDATE SET revision=$3,enabled=$4,ciphertext=$5,updated_at=now(),tested_at=NULL RETURNING *`, [owner, id, revision, apiKey !== null, ciphertext])
    return publicProvider(id, result.rows[0])
  })
}
export async function resolveCredential(owner: string, provider: string, expectedRevision?: number) {
  const row = (await pool.query<CredentialRow>('SELECT * FROM job_assistant.credentials WHERE owner=$1 AND provider=$2', [owner, provider])).rows[0]
  if (!row?.enabled || !row.ciphertext) throw new AppError(409, 'key_required', '请先在 API Key 页面连接自己的模型服务。')
  if (expectedRevision !== undefined && row.revision !== expectedRevision) throw new AppError(409, 'key_changed', 'Key 已更新或停用，本次任务已停止。')
  try { return { apiKey: unseal(encryptionKey, owner, provider, row.revision, row.ciphertext), revision: row.revision } }
  catch { throw new AppError(503, 'key_unavailable', '密钥暂时无法读取，请检查服务加密配置或重新保存。') }
}
export async function putPreferences(owner: string, expectedRevision: number, value: Omit<Preferences, 'revision'>): Promise<Preferences> {
  selectedModel(value.providerId, value.modelId)
  await ensurePreferences(owner)
  const result = await pool.query<PreferenceRow>(`UPDATE job_assistant.preferences SET provider_id=$3,model_id=$4,allow_ai=$5,daily_limit=$6,revision=revision+1
    WHERE owner=$1 AND revision=$2 RETURNING *`, [owner, expectedRevision, value.providerId, value.modelId, value.allowAi, value.dailyLimit])
  if (!result.rows[0]) throw conflict()
  return preferenceView(result.rows[0])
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
