import test from 'node:test'
import assert from 'node:assert/strict'
import { readOpportunityDetail } from '../src/opportunities/read.js'
import { RagError } from '../src/rag/client.js'
import type { OpportunityDetail } from '../../shared/opportunities.js'
import type { RagDocument } from '../src/rag/types.js'
const job: OpportunityDetail = { id: 'listing', sourceId: 's', sourceName: 'Source', title: 'Role', company: 'Company', locations: [], country: '', category: '', recruitmentType: 'unknown', employmentType: '', salary: '', experience: '', education: '', summary: '', description: '', requirements: '', sourceUrl: 'https://example.com/role', sourceLinkKind: 'detail', availability: 'active', revision: 1, postedAt: null, sourceUpdatedAt: null, fetchedAt: null, snapshotAt: null, firstSeenAt: '', lastSeenAt: '', updatedAt: '', bookmark: { state: 'ready', documentId: 'private', applicationId: 'application', importedRevision: 1, error: null, updatedAt: '' } }
function fixture() {
  let current = { ...job, bookmark: job.bookmark && { ...job.bookmark } }, invalidations = 0
  return { dependencies: { detail: async (owner: string) => { assert.equal(owner, 'owner-A'); return current }, invalidate: async (owner: string, id: string) => { assert.equal(owner, 'owner-A'); assert.equal(id, 'private'); invalidations++; current = { ...current, bookmark: { ...job.bookmark!, state: 'failed', documentId: null, importedRevision: 0 } } } }, invalidations: () => invalidations }
}
test('detail rechecks its own saved document and allows explicit recovery after external deletion', async () => {
  const f = fixture();const result = await readOpportunityDetail('owner-A', { document: async () => { throw new RagError('gone', 404) } }, 'listing', f.dependencies)
  assert.equal(result.bookmark?.state, 'failed'); assert.equal(result.bookmark?.importedRevision, 0); assert.equal(result.bookmark?.applicationId, 'application'); assert.equal(f.invalidations(), 1)
})
test('re-indexing or a failed correction keeps the linked private JD and its application', async () => {
  for (const status of ['processing','stored','failed'] as const) {
    const f = fixture()
    const result = await readOpportunityDetail('owner-A', { document: async () => ({status} as RagDocument) }, 'listing', f.dependencies)
    assert.equal(result.documentStatus, status)
    assert.equal(result.bookmark?.applicationId, 'application')
    assert.equal(result.bookmark?.documentId, 'private')
    assert.equal(f.invalidations(), 0)
  }
})
test('a private storage outage cannot clear a receipt or silently authorize another import', async () => {
  const f = fixture();await assert.rejects(readOpportunityDetail('owner-A', { document: async () => { throw new RagError('unavailable', 503) } }, 'listing', f.dependencies))
  assert.equal(f.invalidations(), 0)
})
test('an unjoined public role never reads another user private storage', async () => {
  let reads = 0; const result = await readOpportunityDetail('owner-A', { document: async () => { reads++;return { status: 'ready' } as RagDocument } }, 'listing', { detail: async () => ({ ...job, bookmark: null }), invalidate: async () => { throw new Error('must not invalidate') } })
  assert.equal(result.bookmark, null); assert.equal(reads, 0)
})
