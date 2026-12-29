import test from 'node:test'
import assert from 'node:assert/strict'
import { AppError } from '../src/errors.js'
import { syncOpportunitySource } from '../src/opportunities/sync.js'
import type { OpportunitySourceDefinition } from '../src/opportunities/types.js'

const source: OpportunitySourceDefinition = { id: 'controlled', name: 'Controlled', homepage: 'https://controlled.invalid', kind: 'open-data', license: 'test fixture', fetch: async () => ({ jobs: [], snapshotAt: null, complete: false, receivedCount: 0, expectedCount: 1, warnings: [] }) }
function fixture(token: string | false = 'lease') {
  const calls: string[] = []
  return { calls, store: {
    ensureSource: async () => { calls.push('ensure') }, claimSource: async () => { calls.push('claim'); return token },
    commitSnapshot: async () => { calls.push('commit'); return { upserted: 0, changed: 0, missing: 0, generation: 1 } },
    failSource: async () => { calls.push('fail') },
  } }
}
test('a busy source is not fetched or represented as a successful refresh', async () => {
  const f = fixture(false)
  const result = await syncOpportunitySource({ ...source, fetch: async () => { throw new Error('must not fetch') } }, f.store, new AbortController().signal)
  assert.equal(result.status, 'busy'); assert.deepEqual(f.calls, ['ensure', 'claim'])
})
test('a fetch/integrity failure persists safe failure and never commits or deletes old catalog rows', async () => {
  const f = fixture()
  const result = await syncOpportunitySource({ ...source, fetch: async () => { throw new AppError(502, 'job_source_integrity', 'Controlled digest mismatch') } }, f.store, new AbortController().signal)
  assert.equal(result.status, 'failed'); assert.equal(result.code, 'job_source_integrity'); assert.deepEqual(f.calls, ['ensure', 'claim', 'fail'])
})
test('an expired snapshot deadline reports a safe timeout and keeps the old generation', async () => {
  const f = fixture()
  const result = await syncOpportunitySource({ ...source, fetch: async () => { throw new DOMException('internal', 'TimeoutError') } }, f.store, new AbortController().signal)
  assert.equal(result.code, 'job_source_timeout')
  assert.match(result.message ?? '', /超时/)
  assert.deepEqual(f.calls, ['ensure', 'claim', 'fail'])
})
test('partial source data stays partial after atomic commit instead of claiming source completeness', async () => {
  const f = fixture(), result = await syncOpportunitySource(source, f.store, new AbortController().signal)
  assert.equal(result.status, 'partial'); assert.equal(result.counts?.generation, 1); assert.deepEqual(f.calls, ['ensure', 'claim', 'commit'])
})
