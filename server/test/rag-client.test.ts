import test from 'node:test'
import assert from 'node:assert/strict'
import { RagClient, RagError } from '../src/rag/client.js'
import { createHash } from 'node:crypto'
import { correctedTextDocx } from '../src/rag/manual-docx.js'

test('rejected file uploads explain how to recover without exposing upstream diagnostics', async () => {
  const original = globalThis.fetch
  const rag = new RagClient('http://127.0.0.1:18091', 'synthetic')
  try {
    for (const status of [400, 413]) {
      globalThis.fetch = async () => Response.json({ success: false, error: { message: 'private diagnostic' } }, { status })
      await assert.rejects(rag.uploadResume(new Blob(['DOCX']), 'sample', 'sample.docx'),
        e => e instanceof RagError && e.status === 422 && e.code === 'invalid_document_file' && e.message.includes('另存为 PDF') && !e.message.includes('private'))
    }
  } finally { globalThis.fetch = original }
})

test('signup collisions and incorrect login credentials have actionable account feedback', async () => {
  const original = globalThis.fetch
  const rag = new RagClient('http://127.0.0.1:18091')
  try {
    for (const [reason, code] of [['user with this username already exists','username_taken'],['user with this email already exists','email_registered']]) {
      globalThis.fetch = async () => Response.json({success:false,error:{message:reason}}, {status:400})
      await assert.rejects(rag.register('示例用户','sample@example.test','example123'), e => e instanceof RagError && e.code === code && e.status === 409)
    }
    globalThis.fetch = async () => Response.json({success:false}, {status:401})
    await assert.rejects(rag.login('sample@example.test','incorrect'), e => e instanceof RagError && e.code === 'login_failed')
  } finally { globalThis.fetch = original }
})

function fixture() {
  const documentId = '00000000-0000-4000-8000-000000000123'
  const versionId = '00000000-0000-4000-8000-000000000456'
  const state = {
    status: 'failed', code: 'needs_ocr', content: 'Go and Redis backend experience.\nNormal English resume text.',
    published: false, publications: 0, searches: 0, dependencyFailure: '', currentVersion: versionId, runVersion: versionId,
    retries: 0, retrySucceeds: false, retryable: true, wrongChild: false, uploads: 0,
  }
  const record = () => ({ id: documentId, kind: 'resume', title: 'SYNTHETIC resume', company: '', revision: 1, current_version_id: state.currentVersion, created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-01T00:00:00Z' })
  const run = () => ({
    id: state.retries ? 'synthetic-child' : 'synthetic-run', parent_run_id: state.retries ? 'synthetic-run' : null,
    document_id: documentId, version_id: state.runVersion, document_kind: 'resume', attempt: state.retries + 1,
    status: state.status, error: state.code ? { code: state.code, retryable: state.retryable } : null,
  })
  const source = () => ({ policy_id: 'synthetic-policy', generation: 1, index_state: 'published', authority: 'authorized', search_blocked: false, source: { document_id: documentId, version_id: state.runVersion, extraction_run_id: run().id } })
  const original = globalThis.fetch
  globalThis.fetch = async (input, options) => {
    const url = new URL(String(input))
    const path = url.pathname
    let data: unknown
    const failed = state.dependencyFailure && path.endsWith(state.dependencyFailure)
    if (failed) return new Response(JSON.stringify({ success: false, error: { code: 'unavailable' } }), { status: 503 })
    if (path === '/api/v1/career/resumes' && options?.method === 'POST') {
      state.uploads++
      data = { document: record(), version: { id: state.currentVersion, source_kind: 'file' } }
    }
    else if (path === '/api/v1/career/resumes') data = [record()]
    else if (path === `/api/v1/career/resumes/${documentId}`) data = { document: record(), versions: [{ id: state.currentVersion, source_kind: 'file', extraction_status: 'not_started' }] }
    else if (path.endsWith('/extractions') && options?.method === 'POST') data = run()
    else if (path.endsWith('/extractions')) data = state.status === 'none' || !path.includes(state.runVersion) ? [] : [run()]
    else if (path === '/api/v1/career/extractions/synthetic-run/retry' && options?.method === 'POST') {
      state.retries++
      if (state.retrySucceeds) { state.status = 'succeeded'; state.code = '' }
      data = state.wrongChild ? { ...run(), version_id: 'other-version' } : run()
    }
    else if (path === '/api/v1/career/extractions/' + run().id) data = run()
    else if (path === '/api/v1/career/extractions/' + run().id + '/output') data = { markdown: state.content }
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

test('only a retryable authorization check timeout starts one new extraction for the same file', async () => {
  for (const code of ['lease_check_timeout', 'access_revoked', 'invalid_file', 'cancelled', 'parser_failure', 'execution_timeout']) {
    const f = fixture()
    try {
      f.state.code = code; f.state.retrySucceeds = true
      const doc = await f.client().uploadResume(new Blob(['DOCX']), 'sample', 'sample.docx')
      const eligible = code === 'lease_check_timeout'
      assert.equal(doc.status, eligible ? 'ready' : 'failed', code)
      assert.equal(f.state.uploads, 1)
      assert.equal(f.state.retries, Number(eligible))
      assert.equal(f.state.publications, Number(eligible))
    } finally { f.restore() }
  }
})

test('repeated check timeouts, wrong retry versions and nonretryable errors never publish', async () => {
  for (const scenario of ['again', 'wrongChild', 'notRetryable']) {
    const f = fixture()
    try {
      f.state.code = 'lease_check_timeout'; f.state.wrongChild = scenario === 'wrongChild'
      f.state.retryable = scenario !== 'notRetryable'
      const doc = await f.client().uploadResume(new Blob(['DOCX']), 'sample', 'sample.docx')
      assert.equal(doc.status, 'failed')
      assert.equal(f.state.retries, Number(f.state.retryable))
      assert.equal(f.state.publications, 0)
    } finally { f.restore() }
  }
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

test('metadata count uses the native total without loading sources, extraction state or original text', async () => {
  const original = globalThis.fetch, paths: string[] = []
  globalThis.fetch = async input => { const url = new URL(String(input)); paths.push(url.pathname + url.search); return new Response(JSON.stringify({ success: true, total: 87, data: [{ id: 'one' }] })) }
  try { assert.equal(await new RagClient('http://controlled.invalid', 'synthetic').countDocuments('resume'), 87); assert.deepEqual(paths, ['/api/v1/career/resumes?limit=1&offset=0']) }
  finally { globalThis.fetch = original }
})

test('metadata count without a total reads every metadata page; source listing continues beyond the former 200 limit', async () => {
  const original = globalThis.fetch, offsets: number[] = [], sourceOffsets: number[] = []
  const policies = Array.from({ length: 205 }, (_, i) => ({ policy_id: 'policy-' + i, generation: 1, authority: 'authorized', index_state: 'published', source: { document_id: i === 204 ? 'job' : 'other-' + i, version_id: 'version' } }))
  globalThis.fetch = async input => {
    const url = new URL(String(input)), offset = Number(url.searchParams.get('offset') ?? 0), limit = Number(url.searchParams.get('limit') ?? 100)
    let data: unknown, total: number | undefined
    if (url.pathname.endsWith('/resumes')) { offsets.push(offset); data = Array.from({ length: Math.min(limit, Math.max(0, 201 - offset)) }, (_, i) => ({ id: String(offset + i) })) }
    else if (url.pathname.endsWith('/knowledge/sources')) { assert.ok(limit <= 20, 'native policy pagination permits at most 20 rows'); sourceOffsets.push(offset); data = policies.slice(offset, offset + limit); total = policies.length }
    else if (url.pathname.endsWith('/jobs/job')) data = { document: { id: 'job', kind: 'job', current_version_id: 'version', revision: 1 }, versions: [{ id: 'version', source_kind: 'manual', extracted_text: 'Owned private text.' }] }
    else throw Error('Unexpected metadata route')
    return new Response(JSON.stringify({ success: true, data, total }))
  }
  try {
    const client = new RagClient('http://controlled.invalid', 'synthetic')
    assert.equal(await client.countDocuments('resume'), 201); assert.deepEqual(offsets, [0, 0, 100, 200])
    assert.equal((await client.document('job', 'job')).status, 'ready'); assert.deepEqual(sourceOffsets, Array.from({ length: 11 }, (_, index) => index * 20))
  } finally { globalThis.fetch = original }
})

test('historical file text is selected by exact version, source hash and frozen text SHA instead of current/latest output', async () => {
  const original = globalThis.fetch, outputs: string[] = [], sha = (value: string) => createHash('sha256').update(value).digest('hex')
  const doc = 'doc', old = 'old-version', current = 'new-version', sourceSha = sha('raw-original')
  globalThis.fetch = async input => {
    const path = new URL(String(input)).pathname; let data: unknown
    if (path.endsWith('/resumes/doc')) data = { document: { id: doc, kind: 'resume', current_version_id: current, revision: 2 }, versions: [{ id: old, document_id: doc, source_kind: 'file', sha256: sourceSha, title: 'Old original' }, { id: current, source_kind: 'file' }] }
    else if (path.endsWith('/extractions')) data = [{ id: 'wrong-version', version_id: current, document_id: doc, source_sha256: sourceSha, status: 'succeeded' }, ...['first', 'pinned'].map(id => ({ id, document_id: doc, version_id: old, source_sha256: sourceSha, status: 'succeeded' }))]
    else if (path.endsWith('/output')) { const id = path.split('/').at(-2) ?? ''; outputs.push(id); data = { markdown: id === 'pinned' ? 'Frozen exact text' : 'Other parser output' } }
    else throw Error('Unexpected history route')
    return new Response(JSON.stringify({ success: true, data, total: Array.isArray(data) ? data.length : undefined }))
  }
  try {
    const client = new RagClient('http://controlled.invalid', 'synthetic'), result = await client.readVersionText(doc, 'resume', old, sha('Frozen exact text'))
    assert.equal(result.versionId, old); assert.equal(result.document.versionId, old); assert.equal(result.text, 'Frozen exact text'); assert.equal(result.extractionRunId, 'pinned')
    assert.ok(!outputs.includes('wrong-version'))
    await assert.rejects(client.readVersionText(doc, 'resume', old), error => error instanceof RagError && error.code === 'historical_text_ambiguous')
    await assert.rejects(client.readVersionText(doc, 'resume', old, sha('Not stored')), error => error instanceof RagError && error.code === 'historical_text_unavailable')
  } finally { globalThis.fetch = original }
})

test('historical manual text and downloads remain bound to the selected owned version and verified bytes', async () => {
  const original = globalThis.fetch, bytes = Buffer.from('旧岗位原文\r\n第二行\n末行。\n'), digest = createHash('sha256').update(bytes).digest('hex')
  let corrupt = false, denied = false, downloads = 0, invalidSha = false, invalidSize = false
  globalThis.fetch = async input => {
    const path = new URL(String(input)).pathname
    if (denied) return new Response(JSON.stringify({ success: false }), { status: 404 })
    if (path.endsWith('/download')) { downloads++; return new Response(JSON.stringify({ success: false }), { status: 404 }) }
    return new Response(JSON.stringify({ success: true, data: { document: { id: 'job', kind: 'job', revision: 2, current_version_id: 'current' }, versions: [{ id: 'old', document_id: 'job', source_kind: 'manual', version_number: 1, title: 'Old', extracted_text: corrupt ? 'corrupt content' : bytes.toString(), byte_size: bytes.length + (invalidSize ? 1 : 0), sha256: invalidSha ? '0'.repeat(64) : digest }, { id: 'current', source_kind: 'manual', extracted_text: 'Current content' }] } }))
  }
  try {
    const client = new RagClient('http://controlled.invalid', 'synthetic')
    assert.equal((await client.readVersionText('job', 'job', 'old', digest)).text, bytes.toString())
    const download = await client.downloadVersion('job', 'job', 'old')
    assert.deepEqual(download.data, bytes); assert.equal(download.filename, 'Old-v1.txt'); assert.equal(download.mime, 'text/plain; charset=utf-8'); assert.equal(downloads, 0)
    corrupt = true; await assert.rejects(client.downloadVersion('job', 'job', 'old'), error => error instanceof RagError && error.code === 'invalid_document_file')
    corrupt = false; invalidSha = true; await assert.rejects(client.downloadVersion('job', 'job', 'old'), error => error instanceof RagError && error.code === 'invalid_document_file')
    invalidSha = false; invalidSize = true; await assert.rejects(client.downloadVersion('job', 'job', 'old'), error => error instanceof RagError && error.code === 'invalid_document_file')
    denied = true; await assert.rejects(client.readVersionText('job', 'job', 'old'), error => error instanceof RagError && error.status === 404)
    await assert.rejects(client.downloadVersion('job', 'job', 'old'), error => error instanceof RagError && error.status === 404); assert.equal(downloads, 0)
  } finally { globalThis.fetch = original }
})

test('historical file downloads use the native version endpoint and reject changed bytes', async () => {
  const original = globalThis.fetch, bytes = Buffer.from('SYNTHETIC ORIGINAL PDF'), digest = createHash('sha256').update(bytes).digest('hex')
  let corrupt = false, downloads = 0
  globalThis.fetch = async input => {
    const path = new URL(String(input)).pathname
    if (path.endsWith('/download')) { assert.equal(path, '/api/v1/career/resumes/doc/versions/old/download'); downloads++; return new Response(corrupt ? Buffer.from('X'.repeat(bytes.length)) : bytes) }
    assert.equal(path, '/api/v1/career/resumes/doc')
    return Response.json({ success: true, data: { document: { id: 'doc', kind: 'resume', current_version_id: 'new' }, versions: [{ id: 'old', document_id: 'doc', source_kind: 'file', file_name: 'original.pdf', media_type: 'application/pdf', byte_size: bytes.length, sha256: digest }] } })
  }
  try {
    const client = new RagClient('http://controlled.invalid', 'synthetic')
    assert.deepEqual(await client.downloadVersion('doc', 'resume', 'old'), { data: bytes, filename: 'original.pdf', mime: 'application/pdf' })
    corrupt = true; await assert.rejects(client.downloadVersion('doc', 'resume', 'old'), error => error instanceof RagError && error.code === 'invalid_document_file')
    assert.equal(downloads, 2)
  } finally { globalThis.fetch = original }
})

test('manual correction DOCX bytes are deterministic and preserve special characters without executable XML', () => {
  const value = '人工校正 <name> & "quotes"\nTypeScript / Go\n保留事实。'
  assert.deepEqual(correctedTextDocx(value), correctedTextDocx(value))
  assert.ok(Buffer.from(correctedTextDocx(value)).includes(Buffer.from('&lt;name&gt; &amp; &quot;quotes&quot;')))
  assert.throws(() => correctedTextDocx('  ')); assert.throws(() => correctedTextDocx('x\u0001'))
})

test('a replayed old version operation cannot return or publish a newer current version as its result', async () => {
  const original = globalThis.fetch
  let detailReads = 0
  globalThis.fetch = async input => {
    const path = new URL(String(input)).pathname
    if (path.endsWith('/resumes/doc/versions')) return Response.json({ success: true, data: { document: { id: 'doc', kind: 'resume', revision: 3, current_version_id: 'v3' }, version: { id: 'v2', source_kind: 'file' }, replayed: true } })
    detailReads++; throw new Error('No newer source should be parsed or published')
  }
  try {
    await assert.rejects(new RagClient('http://controlled.invalid', 'synthetic').uploadVersion('doc', 'resume', new Blob(['synthetic']), 'source.docx', { title: 'synthetic', expectedRevision: 1, requestKey: 'synthetic' }), error => error instanceof RagError && error.code === 'version_changed')
    assert.equal(detailReads, 0)
  } finally { globalThis.fetch = original }
})

test('retry pins its original failed run and stable key, and only publishes after a usable successful replacement output', async () => {
  const original = globalThis.fetch, retryKeys: string[] = []
  const document = { id: 'doc', kind: 'resume', current_version_id: 'v1', revision: 1 }
  let published = false, retries = 0
  globalThis.fetch = async (input, options) => {
    const path = new URL(String(input)).pathname; let data: unknown
    if (path.endsWith('/resumes/doc')) data = { document, versions: [{ id: 'v1', source_kind: 'file' }] }
    else if (path.endsWith('/extractions/failed')) data = { id: 'failed', document_id: 'doc', document_kind: 'resume', version_id: 'v1', status: 'failed', error: { retryable: true } }
    else if (path.endsWith('/extractions/failed/retry')) { retries++; retryKeys.push(JSON.parse(String(options?.body)).idempotency_key); data = { id: 'replacement' } }
    else if (path.endsWith('/extractions/replacement')) data = { id: 'replacement', status: 'succeeded' }
    else if (path.endsWith('/extractions/replacement/output')) data = { markdown: 'Usable recovered synthetic text.' }
    else if (path.endsWith('/extractions')) data = [{ id: 'replacement', status: 'succeeded' }]
    else if (path.endsWith('/knowledge/sources') && options?.method === 'POST') { published = true; data = { policy_id: 'policy' } }
    else if (path.endsWith('/knowledge/sources')) data = published ? [{ policy_id: 'policy', generation: 1, authority: 'authorized', index_state: 'published', source: { document_id: 'doc', version_id: 'v1', extraction_run_id: 'replacement' } }] : []
    else throw new Error('Unexpected retry route')
    return Response.json({ success: true, data, total: Array.isArray(data) ? data.length : undefined })
  }
  try {
    const client = new RagClient('http://controlled.invalid', 'synthetic')
    assert.equal((await client.reprocess('doc', 'resume', 'v1', 1, 'stable-operation', 'failed')).status, 'ready')
    assert.equal((await client.reprocess('doc', 'resume', 'v1', 1, 'stable-operation', 'failed')).status, 'ready')
    assert.equal(retries, 2); assert.equal(retryKeys[0], retryKeys[1])
  } finally { globalThis.fetch = original }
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

test('100 indexed text jobs share metadata pages and use five scoped searches, without any detail reads', async () => {
  const jobs = Array.from({ length: 100 }, (_, i) => ({ id: 'job-' + i, kind: 'job', current_version_id: 'v-' + i }))
  const sources = jobs.map(j => ({ policy_id: j.id, generation: 1, index_state: 'published', authority: 'authorized',
    source: { document_id: j.id, version_id: j.current_version_id } }))
  const previous = globalThis.fetch, batches: string[][] = []
  let count = 0
  globalThis.fetch = async (input, options) => {
    const url = new URL(String(input)), path = url.pathname.split('/').at(-1)
    count++
    if (path === 'search') {
      const ids: string[] = JSON.parse(String(options?.body)).selections.map((s: { policy_id: string }) => s.policy_id)
      batches.push(ids)
      const data = ids.includes('job-99') ? [{ policy_id: 'job-99', generation: 1, source: sources[99]!.source,
        evidence: { start: 0, end: 6, quote: 'needle' }, score: 1 }] : []
      return Response.json({ success: true, data })
    }
    const all = path === 'resumes' ? [] : path === 'jobs' ? jobs : path === 'sources' ? sources : null
    assert.ok(all, 'unexpected document details requested')
    const offset = Number(url.searchParams.get('offset')), limit = Number(url.searchParams.get('limit'))
    return Response.json({ success: true, data: all.slice(offset, offset + limit), total: all.length })
  }
  try {
    const client = new RagClient('http://controlled.invalid', 'synthetic')
    const ids = jobs.map(j => j.id)
    const found = await client.searchDocuments('needle', ids)
    assert.equal(count, 12)
    assert.equal(found.hits[0]?.documentId, 'job-99')
    assert.deepEqual(batches.flat(), ids)
    assert.equal(batches.length, 5)
    sources[99]!.authority = 'revoked'
    await assert.rejects(client.searchDocuments('needle', ids), (error: RagError) => error.status === 409)
    await assert.rejects(client.searchDocuments('needle', ['unknown']), (error: RagError) => error.status === 404)
    assert.equal(batches.length, 5)
  } finally { globalThis.fetch = previous }
})

test('manual corrections reject XML-invalid text and count CR lines like LF', () => {
  for (const text of ['a\ufffe', 'b\uffff', '\ud800', '\udfff', 'a\r'.repeat(2000)]) assert.throws(() => correctedTextDocx(text))
  assert.deepEqual(correctedTextDocx('甲\r乙\r\n🙂'), correctedTextDocx('甲\n乙\n🙂'))
})

test('empty resume files fail before upload', async () => {
  await assert.rejects(new RagClient('http://127.0.0.1:1').uploadResume(new Blob(), 'empty'), e => e instanceof RagError && e.status === 422)
})
