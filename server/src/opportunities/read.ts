import type { OpportunityDetail } from '../../../shared/opportunities.js'
import type { RagDocument } from '../rag/types.js'
import { OpportunityStore, opportunityDatabase } from './store.js'
import { invalidateSavedDocument } from './join.js'

interface SavedJobReader { document(id: string, kind: 'job'): Promise<RagDocument> }
interface DetailDependencies { detail(owner: string, id: string): Promise<OpportunityDetail>; invalidate(owner: string, documentId: string): Promise<void> }
export async function readOpportunityDetail(owner: string, rag: SavedJobReader, id: string, dependencies?: DetailDependencies): Promise<OpportunityDetail> {
  const catalog = dependencies ?? await defaultDependencies()
  const job = await catalog.detail(owner, id), receipt = job.bookmark
  if (receipt?.state !== 'ready' || !receipt.documentId) return job
  try {
    const document = await rag.document(receipt.documentId, 'job')
    return { ...job, documentStatus: document.status }
  } catch (error) {
    // An outage/expired session is not evidence that a user's saved document was deleted.
    if (!(error instanceof Error) || !('status' in error) || ![403, 404].includes(Number(error.status))) throw error
  }
  await catalog.invalidate(owner, receipt.documentId)
  return catalog.detail(owner, id)
}

async function defaultDependencies(): Promise<DetailDependencies> {
  const store = new OpportunityStore(await opportunityDatabase())
  return { detail: (owner, id) => store.detail(owner, id), invalidate: invalidateSavedDocument }
}
