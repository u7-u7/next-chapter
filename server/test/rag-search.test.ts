import assert from 'node:assert/strict'
import test from 'node:test'
import { RagClient, RagError } from '../src/rag/client.js'

test('private search negotiates modes without widening selection or accepting stale evidence', async t => {
  const client = new RagClient('http://controlled.invalid', 'synthetic')
  const sources = ['selected', 'other'].map(id => ({
    policy_id: id, generation: 1, authority: 'authorized', index_state: 'published',
    source: { document_id: id, version_id: id + '-v1' },
  }))
  const selected = [{ policyId: 'selected', generation: 1 }]
  let legacy = false, hit = sources[0]!, requests = 0
  t.mock.method(globalThis, 'fetch', async (_url: string, options: RequestInit) => {
    requests++
    const mode = new Headers(options.headers).get('X-Career-Search-Mode')
    assert.ok(mode)
    assert.deepEqual(JSON.parse(String(options.body)).selections, [{ policy_id: 'selected', generation: 1 }])
    return Response.json({ success: true, data: [{ ...hit, evidence: { start: 0, end: 10, quote: 'Kubernetes' }, score: 1 }] },
      { headers: legacy ? {} : { 'X-Career-Search-Mode': mode } })
  })
  for (const mode of ['hybrid', 'vector', 'keyword'] as const) {
    const result = await client.search('k8s', selected, sources, 8, mode)
    assert.equal(result.mode, mode)
    assert.equal(result.hits[0]?.text, 'Kubernetes')
  }
  legacy = true
  assert.equal((await client.search('k8s', selected, sources)).mode, 'keyword')
  legacy = false
  hit = sources[1]!
  const stale = (err: unknown) => err instanceof RagError && err.code === 'stale_search_selection'
  await assert.rejects(client.search('k8s', selected, sources), stale)
  hit = { ...sources[0]!, source: { document_id: 'selected', version_id: 'v2' } }
  await assert.rejects(client.search('k8s', selected, sources, 8, 'vector'), stale)
  sources[0]!.authority = 'revoked'
  await assert.rejects(client.search('k8s', selected, sources), stale)
  assert.equal(requests, 6)
})
