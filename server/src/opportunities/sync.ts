import { AppError } from '../errors.js'
import { OpportunityStore, opportunityDatabase } from './store.js'
import type { SnapshotCounts } from './store.js'
import type { OpportunitySourceDefinition } from './types.js'

type SyncStore = Pick<OpportunityStore, 'ensureSource' | 'claimSource' | 'commitSnapshot' | 'failSource'>
export interface SourceSyncResult { sourceId: string; status: 'ready' | 'partial' | 'busy' | 'failed'; counts?: SnapshotCounts; code?: string; message?: string }
export async function syncOpportunitySource(source: OpportunitySourceDefinition, store: SyncStore, signal: AbortSignal, minimumHours = 0): Promise<SourceSyncResult> {
  signal.throwIfAborted()
  await store.ensureSource(source)
  const token = await store.claimSource(source.id, minimumHours)
  if (!token) return { sourceId: source.id, status: 'busy' }
  try {
    const snapshot = await source.fetch(signal)
    signal.throwIfAborted()
    const counts = await store.commitSnapshot(source.id, token, snapshot)
    const complete = snapshot.complete && snapshot.jobs.length === snapshot.receivedCount && (snapshot.expectedCount === null || snapshot.expectedCount === snapshot.receivedCount)
    return { sourceId: source.id, status: complete ? 'ready' : 'partial', counts }
  } catch (error) {
    const code = signal.aborted ? 'source_aborted' : error instanceof AppError ? error.code
      : error instanceof Error && error.name === 'TimeoutError' ? 'job_source_timeout' : 'job_source_sync_failed'
    await store.failSource(source.id, token, code)
    const message = code === 'job_source_timeout' ? '读取来源或处理快照超时，已保留旧目录。请稍后重试该来源。'
      : error instanceof AppError ? error.message.slice(0, 300) : '来源读取或校验失败，已保留旧目录。'
    return { sourceId: source.id, status: 'failed', code, message }
  }
}
export async function syncOpportunitySources(ids: string[], signal: AbortSignal, onResult?: (result: SourceSyncResult) => void, minimumHours = 0): Promise<SourceSyncResult[]> {
  const { opportunitySources } = await import('./sources.js')
  const selected = ids.length ? ids.map(id => opportunitySources.find(source => source.id === id)) : opportunitySources
  if (selected.some(source => !source)) throw new AppError(422, 'invalid_job_source', '请选择已注册的岗位来源。')
  const store = new OpportunityStore(await opportunityDatabase()), results: SourceSyncResult[] = []
  for (const source of selected) {
    if (!source) continue
    const result = await syncOpportunitySource(source, store, signal, minimumHours)
    results.push(result); onResult?.(result)
    if (signal.aborted) break
  }
  return results
}
