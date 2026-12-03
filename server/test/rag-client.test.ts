import test from 'node:test'
import assert from 'node:assert/strict'
import { RagClient, RagError } from '../src/rag/client.js'

function fixture() {
  const documentId = '00000000-0000-4000-8000-000000000123'
  const versionId = '00000000-0000-4000-8000-000000000456'
  const state = {
    status: 'failed', code: 'needs_ocr', content: 'Go and Redis backend experience.\nNormal English resume text.',
    published: false, publications: 0, searches: 0, dependencyFailure: '', currentVersion: versionId, runVersion: versionId,
  }
  const record = () => ({ id: documentId, kind: 'resume', title: 'SYNTHETIC resume', company: '', revision: 1, current_version_id: state.currentVersion, created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-01T00:00:00Z' })
  const run = () => ({ id: 'synthetic-run', status: state.status, error: state.code ? { code: state.code } : null })
  const source = () => ({ policy_id: 'synthetic-policy', generation: 1, index_state: 'published', authority: 'authorized', search_blocked: false, source: { document_id: documentId, version_id: state.runVersion, extraction_run_id: 'synthetic-run' } })
  const original = globalThis.fetch
  globalThis.fetch = async (input, options) => {
    const url = new URL(String(input))
    const path = url.pathname
    let data: unknown
    const failed = state.dependencyFailure && path.endsWith(state.dependencyFailure)
    if (failed) return new Response(JSON.stringify({ success: false, error: { code: 'unavailable' } }), { status: 503 })
    if (path === '/api/v1/career/resumes' && options?.method === 'POST') data = { document: record() }
    else if (path === '/api/v1/career/resumes') data = [record()]
    else if (path === `/api/v1/career/resumes/${documentId}`) data = { document: record(), versions: [{ id: state.currentVersion, source_kind: 'file', extraction_status: 'not_started' }] }
    else if (path.endsWith('/extractions') && options?.method === 'POST') data = run()
    else if (path.endsWith('/extractions')) data = state.status === 'none' || !path.includes(state.runVersion) ? [] : [run()]
    else if (path === '/api/v1/career/extractions/synthetic-run') data = run()
    else if (path === '/api/v1/career/extractions/synthetic-run/output') data = { markdown: state.content }
    else if (path === '/api/v1/career/knowledge/sources' && options?.method === 'POST') { state.publications += 1; state.published = true; data = source() }
    else if (path === '/api/v1/career/knowledge/sources') data = state.published ? [source()] : []
    else if (path === '/api/v1/career/knowledge/search') { state.searches += 1; data = [] }
    else throw new Error('Unexpected controlled RAG route: ' + path)
    return new Response(JSON.stringify({ success: true, data, total: Array.isArray(data) ? data.length : undefined }), { headers: { 'Content-Type': 'application/json' } })
  }
  return {
    state, documentId, versionId,
    client: () => new RagClient('http://controlled.invalid', 'SYNTHETIC-PRIVATE-TOKEN'),
    restore: () => { globalThis.fetch = original },
  }
}

test('a failed scanned extraction remains failed with an actionable explanation after fresh list, detail and text requests', async () => {
  const f = fixture()
  try {
    const immediate = await f.client().uploadResume(new Blob(['SYNTHETIC PDF']), 'SYNTHETIC resume', 'synthetic.pdf')
    const listed = (await f.client().listDocuments('resume'))[0]!
    const detail = await f.client().document(f.documentId, 'resume')
    for (const current of [immediate, listed, detail]) {
      assert.equal(current.status, 'failed')
      assert.match(current.error ?? '', /OCR.*文字版 PDF 或 DOCX/)
    }
    await assert.rejects(f.client().readText(f.documentId, 'resume'), error => error instanceof RagError && error.code === 'source_not_extracted')
    assert.equal(f.state.publications, 0)
  } finally { f.restore() }
})

test('only durable active runs are processing; success must be indexed and terminal retries stop processing', async () => {
  const f = fixture()
  try {
    for (const status of ['queued', 'running']) {
      f.state.status = status
      assert.equal((await f.client().listDocuments('resume'))[0]?.status, 'processing')
      assert.equal((await f.client().document(f.documentId, 'resume')).status, 'processing')
    }
    for (const status of ['failed', 'cancelled', 'timed_out']) {
      f.state.status = status; f.state.code = ''
      const current = (await f.client().listDocuments('resume'))[0]!
      assert.equal(current.status, 'failed')
      assert.ok(current.error)
    }
    f.state.status = 'none'
    assert.equal((await f.client().document(f.documentId, 'resume')).status, 'stored')
    f.state.status = 'succeeded'
    assert.equal((await f.client().listDocuments('resume'))[0]?.status, 'stored', 'a successful parser is not proof of a published index')
    f.state.published = true
    assert.equal((await f.client().listDocuments('resume'))[0]?.status, 'ready')
    assert.equal((await f.client().readText(f.documentId, 'resume')).text, f.state.content, 'healthy English text does not require CJK characters')
  } finally { f.restore() }
})

test('upload success and refresh agree on ready only after usable extraction and publication', async () => {
  const f = fixture()
  try {
    f.state.status = 'succeeded'; f.state.code = ''; f.state.content = '合成中文经历：Go 后端开发。\n\tRedis 缓存联调。'
    const uploaded = await f.client().uploadResume(new Blob(['SYNTHETIC DOCX']), 'SYNTHETIC resume', 'synthetic.docx')
    assert.equal(uploaded.status, 'ready')
    assert.equal(f.state.publications, 1)
    assert.equal((await f.client().listDocuments('resume'))[0]?.status, 'ready')
    assert.equal((await f.client().document(f.documentId, 'resume')).status, 'ready')
    assert.equal((await f.client().readText(f.documentId, 'resume')).text, f.state.content)
  } finally { f.restore() }
})

test('unreadable font output is never newly published or exposed to AI, including an already-published bad source after refresh', async () => {
  const f = fixture()
  try {
    f.state.status = 'succeeded'; f.state.code = ''; f.state.content = 'x'.repeat(200) + '\u0001'.repeat(32)
    const uploaded = await f.client().uploadResume(new Blob(['SYNTHETIC PDF']), 'SYNTHETIC resume', 'synthetic.pdf')
    assert.equal(uploaded.status, 'failed')
    assert.match(uploaded.error ?? '', /异常字符/)
    assert.equal(f.state.publications, 0)
    f.state.published = true
    assert.equal((await f.client().listDocuments('resume'))[0]?.status, 'failed')
    assert.equal((await f.client().document(f.documentId, 'resume')).status, 'failed')
    await assert.rejects(f.client().readText(f.documentId, 'resume'), error => error instanceof RagError && error.code === 'source_text_unreadable')
    await assert.rejects(f.client().search('Redis', [{ policyId: 'synthetic-policy', generation: 1 }]), error => error instanceof RagError && error.code === 'source_text_unreadable')
    assert.equal(f.state.searches, 0)
  } finally { f.restore() }
})

test('empty successful output is rejected, and old failed versions do not contaminate the current version', async () => {
  const f = fixture()
  try {
    f.state.status = 'succeeded'; f.state.code = ''; f.state.content = ' \n\t\u200b'
    const uploaded = await f.client().uploadResume(new Blob(['SYNTHETIC PDF']), 'SYNTHETIC resume', 'synthetic.pdf')
    assert.equal(uploaded.status, 'failed')
    assert.equal(f.state.publications, 0)
    f.state.status = 'failed'; f.state.code = 'needs_ocr'; f.state.currentVersion = '00000000-0000-4000-8000-000000000789'
    const current = await f.client().document(f.documentId, 'resume')
    assert.equal(current.status, 'stored')
    assert.equal(current.error, undefined)
  } finally { f.restore() }
})

test('dependency failures propagate instead of being converted to a successful ready or stored status', async () => {
  const f = fixture()
  try {
    f.state.dependencyFailure = '/extractions'
    await assert.rejects(f.client().listDocuments('resume'), error => error instanceof RagError && error.status === 503)
    f.state.status = 'succeeded'; f.state.published = true; f.state.dependencyFailure = '/output'
    await assert.rejects(f.client().document(f.documentId, 'resume'), error => error instanceof RagError && error.status === 503)
  } finally { f.restore() }
})

test('a stable job import recovers an acknowledged-lost publication without another private document or index', async () => {
  const original = globalThis.fetch, keys: string[] = [], publications: string[] = []
  const documentId = '00000000-0000-4000-8000-000000000111', versionId = '00000000-0000-4000-8000-000000000222'
  let created = 0, published = false
  const document = { id: documentId, kind: 'job', title: 'SYNTHETIC role', company: 'SYNTHETIC', revision: 1, current_version_id: versionId }
  globalThis.fetch = async (input, options) => {
    const path = new URL(String(input)).pathname
    let data: unknown
    if (path === '/api/v1/career/jobs' && options?.method === 'POST') {
      const value = JSON.parse(String(options.body)) as { idempotency_key: string }
      if (!keys.includes(value.idempotency_key)) created++
      keys.push(value.idempotency_key); data = { document }
    } else if (path === `/api/v1/career/jobs/${documentId}`) data = { document, versions: [{ id: versionId, source_kind: 'manual', extracted_text: 'A real import snapshot.' }] }
    else if (path === '/api/v1/career/knowledge/sources' && options?.method === 'POST') {
      publications.push((JSON.parse(String(options.body)) as { idempotency_key: string }).idempotency_key)
      published = true
      throw new Error('Controlled lost acknowledgement after durable publication')
    } else if (path === '/api/v1/career/knowledge/sources') data = published ? [{ policy_id: 'synthetic-policy', generation: 1, index_state: 'published', authority: 'authorized', source: { document_id: documentId, version_id: versionId } }] : []
    else throw new Error('Unexpected controlled import route')
    return new Response(JSON.stringify({ success: true, data, total: Array.isArray(data) ? data.length : undefined }))
  }
  try {
    const client = new RagClient('http://controlled.invalid', 'SYNTHETIC-PRIVATE-TOKEN')
    const operation = '00000000-0000-4000-8000-000000000333', input = { title: 'SYNTHETIC role', company: 'SYNTHETIC', text: 'A real import snapshot.' }
    assert.equal((await client.createJob(input, operation)).status, 'failed')
    assert.equal((await client.createJob(input, operation)).status, 'ready')
    assert.equal(created, 1); assert.deepEqual(keys, [operation, operation]); assert.equal(publications.length, 1)
    assert.notEqual(publications[0], operation, 'native document and publication operations use separate stable identities')
  } finally { globalThis.fetch = original }
})

test('publication waits for queued indexing to become readable without issuing another publication', async () => {
  const original = globalThis.fetch
  const id = '00000000-0000-4000-8000-000000000777', version = '00000000-0000-4000-8000-000000000888'
  const record = { id, kind: 'job', title: 'SYNTHETIC', company: '', revision: 1, current_version_id: version }
  let publications = 0, sourceReads = 0
  globalThis.fetch = async (input, options) => {
    const path = new URL(String(input)).pathname
    let data: unknown
    if (path === '/api/v1/career/jobs' && options?.method === 'POST') data = { document: record }
    else if (path === `/api/v1/career/jobs/${id}`) data = { document: record, versions: [{ id: version, source_kind: 'manual', extracted_text: 'Queued source snapshot' }] }
    else if (path === '/api/v1/career/knowledge/sources' && options?.method === 'POST') { publications++; data = { index_state: 'pending' } }
    else if (path === '/api/v1/career/knowledge/sources') { sourceReads++; data = sourceReads > 1 ? [{ policy_id: 'p', generation: 1, index_state: 'published', authority: 'authorized', source: { document_id: id, version_id: version } }] : [] }
    else throw new Error('Unexpected controlled indexing request')
    return new Response(JSON.stringify({ success: true, data, total: Array.isArray(data) ? data.length : undefined }))
  }
  try {
    const document = await new RagClient('http://controlled.invalid', 'SYNTHETIC').createJob({ title: 'SYNTHETIC', text: 'Queued source snapshot' })
    assert.equal(document.status, 'ready'); assert.equal(publications, 1); assert.equal(sourceReads, 2)
  } finally { globalThis.fetch = original }
})

test('job attachments check the owned current file version and its checksum before returning the original', async () => {
  const { createHash } = await import('node:crypto')
  const original = globalThis.fetch
  const data = Uint8Array.from([37, 80, 68, 70, 10])
  const metadata = { id: 'version', source_kind: 'file', byte_size: data.length, file_name: '岗位.pdf', sha256: createHash('sha256').update(data).digest('hex') }
  let mayRead = true, downloads = 0
  globalThis.fetch = async (input, init) => {
    assert.equal(new Headers(init?.headers).get('Authorization'), 'Bearer synthetic-user')
    const path = new URL(String(input)).pathname
    if (path === '/api/v1/career/jobs/owned') return mayRead
      ? Response.json({ success: true, data: { document: { current_version_id: 'version' }, versions: [metadata] } })
      : Response.json({ success: false }, { status: 404 })
    assert.equal(path, '/api/v1/career/jobs/owned/versions/version/download')
    downloads++
    return new Response(data)
  }
  try {
    const client = new RagClient('https://example.test', 'synthetic-user')
    assert.deepEqual(await client.downloadJobFile('owned'), { data: Buffer.from(data), filename: '岗位.pdf', mime: 'application/pdf' })
    metadata.sha256 = '0'.repeat(64)
    await assert.rejects(() => client.downloadJobFile('owned'), /文件校验未通过/)
    metadata.source_kind = 'manual'
    await assert.rejects(() => client.downloadJobFile('owned'), /没有可下载的附件/)
    mayRead = false
    await assert.rejects(() => client.downloadJobFile('owned'), (e: RagError) => e.status === 404)
    assert.equal(downloads, 2)
  } finally { globalThis.fetch = original }
})
