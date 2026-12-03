import type { Application } from '../../../shared/contracts.js'
import { applicationTransferClientId, applicationTransferInput, previewApplicationCsv, type ApplicationCsvMapping, type ApplicationCsvTable, type ApplicationTransferInput, type ApplicationTransferRow } from '../../../shared/application-transfer.js'
import { ApiError, errorMessage } from './api.js'

export type ApplicationImportState = 'invalid' | 'duplicate' | 'existing' | 'pending' | 'running' | 'succeeded' | 'failed' | 'unknown'
export interface ApplicationImportRow extends ApplicationTransferRow { clientId: string | null; state: ApplicationImportState; message: string }
export interface ApplicationImportGateway {
  list(signal: AbortSignal): Promise<Application[]>
  save(input: ApplicationTransferInput, clientId: string, signal: AbortSignal): Promise<Application>
}
export interface ApplicationImportOptions {
  owner: string; ownerNow(): string; signal: AbortSignal; gateway: ApplicationImportGateway
  onRecords(records: Application[]): void; onSaved(record: Application): void
}

export async function prepareApplicationImport(table: ApplicationCsvTable, mapping: ApplicationCsvMapping, owner: string, existing: readonly Application[], signal?: AbortSignal): Promise<ApplicationImportRow[]> {
  const rows: ApplicationImportRow[] = [], seen = new Map<string, ApplicationImportRow>(), known = new Set(existing.map(item => item.id))
  for (const preview of previewApplicationCsv(table, mapping)) {
    signal?.throwIfAborted()
    const row: ApplicationImportRow = { ...preview, clientId: null, state: preview.errors.length ? 'invalid' : 'pending', message: '' }
    if (row.payload) {
      row.clientId = await applicationTransferClientId(owner, row)
      const previous = seen.get(row.clientId)
      if (previous && previous.identity !== row.identity) {
        row.state = 'invalid'; row.errors.push(`与第 ${previous.line} 行使用同一编号，但内容不同。`)
        previous.state = 'invalid'; previous.errors.push(`与第 ${row.line} 行使用同一编号，但内容不同。`)
      } else if (previous) { row.state = 'duplicate'; row.message = `与第 ${previous.line} 行完全重复，将跳过。` }
      else if (known.has(row.clientId)) { row.state = 'existing'; row.message = '当前账号已有这个编号，保留现有内容，不覆盖。' }
      if (!previous) seen.set(row.clientId, row)
    }
    rows.push(row)
  }
  return rows
}

export function importableApplicationRows(rows: readonly ApplicationImportRow[]): ApplicationImportRow[] {
  return rows.filter(row => ['pending', 'failed', 'unknown'].includes(row.state) && row.clientId && row.payload)
}

/** Only an explicit caller action starts writes; retries first reconcile the same IDs. */
export async function importApplicationRows(rows: ApplicationImportRow[], options: ApplicationImportOptions): Promise<{ stopped: boolean; message: string }> {
  const current = () => options.owner && options.ownerNow() === options.owner
  if (!current() || options.signal.aborted) return { stopped: true, message: '当前账号已变化或操作已停止。' }
  let records: Application[]
  try { records = await options.gateway.list(options.signal) }
  catch (cause) { return { stopped: true, message: `${errorMessage(cause) || '读取已停止。'} 本轮还没有提交新的记录，可以重试读取核对。` } }
  if (!current() || options.signal.aborted) return { stopped: true, message: '读取已停止，本轮没有开始写入。' }
  options.onRecords(records)
  const known = new Set(records.map(record => record.id))
  for (const row of importableApplicationRows(rows)) {
    if (!current() || options.signal.aborted) return { stopped: true, message: '已停止后续行，已确认的记录保留。' }
    const id = row.clientId, payload = row.payload
    if (!id || !payload) continue
    if (known.has(id)) { row.state = 'existing'; row.message = '读取到已有编号，已保留现有记录，没有覆盖。'; continue }
    row.state = 'running'; row.message = ''
    try {
      const saved = await options.gateway.save(payload, id, options.signal)
      if (!current()) return { stopped: true, message: '账号已变化，旧导入结果不会用于当前空间。' }
      if (saved.id !== id) { row.state = 'unknown'; row.message = '返回编号不匹配，需重新读取核对。'; return { stopped: true, message: '本行结果未确认，后续行未提交。' } }
      known.add(id)
      const matches = JSON.stringify(applicationTransferInput(saved)) === JSON.stringify(payload)
      row.state = matches ? 'succeeded' : 'existing'; row.message = matches ? '已确认保存。' : '编号已存在，服务端保留了现有内容；需要修改时请在管理表编辑。'
      options.onSaved(saved)
    } catch (cause) {
      if (!current()) return { stopped: true, message: '账号已变化，导入已停止。' }
      const unknown = options.signal.aborted || !(cause instanceof ApiError) || cause.status === 0 || cause.status >= 500
      row.state = unknown ? 'unknown' : 'failed'
      row.message = unknown ? '请求可能已送达，结果尚未确认；重试会先读取同一编号。' : errorMessage(cause)
      if (unknown || cause instanceof ApiError && (cause.code === 'scope_changed' || [401, 403].includes(cause.status))) return { stopped: true, message: '已暂停后续行。再次点击重试时会先核对当前账号记录，不自动重发。' }
    }
  }
  return { stopped: false, message: '本轮处理完成。已存在的记录和当前阶段没有被覆盖。' }
}
