import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { Readable } from 'node:stream'
import test from 'node:test'
import { fetchStapplySlice, fetchTencent, sourceMaxBytes, stapplyManifestUrl } from '../src/opportunities/sources.js'
import { normalizeStapply, normalizeTencent, sourceDate } from '../src/opportunities/normalize.js'
import { validateSourceUrl, type SourceHttp } from '../src/opportunities/source-http.js'

const snapshotAt = '2026-12-01T14:30:03.258193+00:00'
const columns = ['global_id', 'url', 'title', 'company', 'ats_type', 'ats_id', 'location', 'country_iso', 'description', 'employment_type', 'salary_summary', 'salary_min', 'raw', 'fetched_at', 'is_stale'] as const
const row = (values: Record<string, string> = {}) => ({ global_id: 'jd:CaseSensitive-1', url: 'https://jobs.example.com/roles/CaseSensitive-1', title: '合成岗位', company: '合成企业', ats_type: 'jd', ats_id: 'CaseSensitive-1', location: '北京市', country_iso: 'CN', description: '普通 JD', employment_type: '', salary_summary: '', salary_min: '', raw: '', fetched_at: '2026-12-01T08:30:16.455332+00:00', is_stale: 'false', ...values })
function fixture(rows: ReturnType<typeof row>[], metadata: Record<string, unknown> = {}) {
  const cell = (value: string) => `"${value.replace(/"/g, '""')}"`
  const csv = Buffer.from([columns.join(','), ...rows.map(value => columns.map(column => cell(value[column] ?? '')).join(','))].join('\r\n'), 'utf8')
  const manifest = { version: '2.0', generated_at: snapshotAt, stale_sources: {}, by_ats: { jd: { csv: 'https://storage.stapply.ai/jobs/v1/jd/jobs.csv', columns, rows: rows.length, size_bytes: csv.length, sha256: createHash('sha256').update(csv).digest('hex'), ...metadata } } }
  const calls: string[] = []
  const http: SourceHttp = async (url, options) => {
    options.signal.throwIfAborted(); calls.push(url)
    const value = url === stapplyManifestUrl ? Buffer.from(JSON.stringify(manifest)) : csv
    return { status: 200, contentLength: value.length, body: Readable.from([value.subarray(0, 7), value.subarray(7, 47), value.subarray(47)]) }
  }
  return { http, calls, csv, manifest }
}

test('streamed CSV handles quoted multiline Chinese, validates bytes/hash/rows and keeps source provenance', async () => {
  const f = fixture([row({ description: '<p>中文第一行，含逗号与 "引号"</p>\n<p>第二行</p><script>doNotExecute()</script><img src="https://evil.invalid/pixel">', salary_summary: '10k-15k/月', employment_type: 'internship' })])
  const result = await fetchStapplySlice('jd', new AbortController().signal, { http: f.http })
  assert.equal(result.complete, true); assert.equal(result.expectedCount, 1); assert.equal(result.receivedCount, 1)
  assert.equal(result.jobs[0]?.externalId, 'jd:CaseSensitive-1')
  assert.match(result.jobs[0]?.description ?? '', /中文第一行，含逗号与 "引号"/)
  assert.match(result.jobs[0]?.description ?? '', /第二行/)
  assert.doesNotMatch(result.jobs[0]?.description ?? '', /doNotExecute|evil\.invalid/)
  assert.equal(result.jobs[0]?.salary, '10k-15k/月')
  assert.equal(result.jobs[0]?.recruitmentType, 'internship')
  assert.equal(result.jobs[0]?.sourceLinkKind, 'board')
  assert.equal(result.jobs[0]?.fetchedAt, '2026-12-01T08:30:16.455332+00:00')
  assert.equal(result.snapshotAt, snapshotAt)
})

test('corrupt checksum or byte size rejects the snapshot instead of applying unverified jobs', async () => {
  for (const change of [{ sha256: '0'.repeat(64) }, { size_bytes: 1 }]) {
    const f = fixture([row()], change)
    await assert.rejects(fetchStapplySlice('jd', new AbortController().signal, { http: f.http }), { code: 'job_source_integrity' })
  }
})

test('mismatched counts, duplicate IDs and invalid rows are partial and retain exact identifier case', async () => {
  const f = fixture([row({ global_id: 'jd:AbC' }), row({ global_id: 'jd:abc' }), row({ global_id: 'jd:AbC' }), row({ global_id: 'jd:invalid', url: 'javascript:alert(1)' })], { rows: 5 })
  const result = await fetchStapplySlice('jd', new AbortController().signal, { http: f.http })
  assert.equal(result.complete, false); assert.equal(result.expectedCount, 5); assert.equal(result.receivedCount, 4)
  assert.deepEqual(result.jobs.map(job => job.externalId), ['jd:AbC', 'jd:abc'])
  assert.ok(result.warnings.length >= 3)
})

test('unknown recruitment/country/salary stays unknown; source stale does not mean closed', () => {
  const result = normalizeStapply(row({ location: 'Somewhere remote', country_iso: '', salary_min: '100000', raw: JSON.stringify({ job_type_code: 'YANFA', recruit_type: { name: '正式', en_name: 'Regular' } }), is_stale: 'true' }), snapshotAt)
  assert.ok(result); assert.equal(result.recruitmentType, 'unknown'); assert.equal(result.country, ''); assert.equal(result.salary, ''); assert.equal(result.availability, 'unknown')
  assert.equal(normalizeStapply(row({ raw: JSON.stringify({ job_subject: { name: 'Graduate - 2027 Start' } }) }), snapshotAt)?.recruitmentType, 'campus')
  assert.equal(normalizeStapply(row({ country_iso: '', location: '深圳市、杭州市' }), snapshotAt)?.country, 'CN')
  assert.equal(sourceDate('2026年02月31日'), null)
})

test('fixed source allowlist rejects arbitrary/private URLs and GB-sized full manifests', async () => {
  for (const url of ['http://storage.stapply.ai/jobs/v1/jd/jobs.csv', 'https://storage.stapply.ai/jobs/v1/all.csv', 'https://127.0.0.1/jobs/v1/jd/jobs.csv', 'https://storage.stapply.ai@127.0.0.1/jobs/v1/jd/jobs.csv', 'https://storage.stapply.ai/jobs/v1/jd/jobs.csv?token=not-allowed']) assert.throws(() => validateSourceUrl(url))
  const f = fixture([row()], { size_bytes: sourceMaxBytes + 1 })
  await assert.rejects(fetchStapplySlice('jd', new AbortController().signal, { http: f.http }), { code: 'job_source_manifest' })
  assert.deepEqual(f.calls, [stapplyManifestUrl])
})

test('Abort destroys a CSV stream and does not return a successful partial snapshot', async () => {
  const f = fixture([row()]), controller = new AbortController()
  let body: Readable | undefined
  const http: SourceHttp = async (url, options) => {
    if (url === stapplyManifestUrl) return f.http(url, options)
    body = Readable.from((async function* () { yield f.csv.subarray(0, 20); await new Promise<void>(resolve => setImmediate(resolve)); controller.abort(); yield f.csv.subarray(20) })())
    return { body, status: 200, contentLength: f.csv.length }
  }
  await assert.rejects(fetchStapplySlice('jd', controller.signal, { http }), error => error instanceof Error && error.name === 'AbortError')
  assert.equal(body?.destroyed, true)
})

function tencentPost(id: number) { return { PostId: String(id), RecruitPostName: `合成腾讯岗位${id}`, CountryName: '中国', LocationName: '深圳', CategoryName: '技术', Responsibility: '第一行\\r\\n第二行', IsValid: true, LastUpdateTime: '2026年12月02日' } }
test('Tencent reads all list pages plus one count recheck, never N+1 details, and does not guess recruitment kind', async () => {
  const calls: string[] = []
  const http: SourceHttp = async url => {
    calls.push(url); const query = new URL(url), page = query.searchParams.get('pageIndex'), size = query.searchParams.get('pageSize')
    const posts = size === '1' ? [tencentPost(1)] : page === '1' ? Array.from({ length: 100 }, (_, index) => tencentPost(index + 1)) : [tencentPost(101)]
    const buffer = Buffer.from(JSON.stringify({ Code: 200, Data: { Count: 101, Posts: posts } }))
    return { body: Readable.from([buffer]), status: 200, contentLength: buffer.length }
  }
  const result = await fetchTencent(new AbortController().signal, { http, now: () => snapshotAt })
  assert.equal(result.complete, true); assert.equal(result.jobs.length, 101); assert.equal(result.receivedCount, 101); assert.equal(calls.length, 3)
  assert.ok(calls.every(url => new URL(url).pathname.endsWith('/Query')))
  assert.equal(result.jobs[0]?.recruitmentType, 'unknown'); assert.equal(result.jobs[0]?.salary, ''); assert.equal(result.jobs[0]?.country, 'CN')
  assert.equal(result.jobs[0]?.description, '第一行\n第二行')
  assert.equal(normalizeTencent({ ...tencentPost(1), IsValid: false }, snapshotAt)?.availability, 'unknown')
})

test('a changed Tencent count makes the source partial rather than silently withdrawing unseen jobs', async () => {
  let calls = 0
  const http: SourceHttp = async () => {
    calls++; const value = { Code: 200, Data: { Count: calls === 1 ? 101 : 102, Posts: calls === 1 ? Array.from({ length: 100 }, (_, index) => tencentPost(index + 1)) : [tencentPost(101)] } }
    const buffer = Buffer.from(JSON.stringify(value)); return { body: Readable.from([buffer]), status: 200, contentLength: buffer.length }
  }
  const result = await fetchTencent(new AbortController().signal, { http })
  assert.equal(result.complete, false); assert.equal(result.jobs.length, 100); assert.equal(result.expectedCount, 101)
  assert.ok(result.warnings.some(value => value.includes('总数')))
})


test('explicit employer title labels fill missing recruitment type without guessing from year or recruiter work', () => {
  assert.equal(normalizeStapply(row({ title: '【27届校招】三维重建算法工程师' }), snapshotAt)?.recruitmentType, 'campus')
  assert.equal(normalizeStapply(row({ title: '【社招】后端开发工程师' }), snapshotAt)?.recruitmentType, 'social')
  assert.equal(normalizeStapply(row({ title: '【实习】产品助理' }), snapshotAt)?.recruitmentType, 'internship')
  assert.equal(normalizeStapply(row({ title: '2027年业务发展负责人' }), snapshotAt)?.recruitmentType, 'unknown')
  assert.equal(normalizeStapply(row({ title: '校招招聘专家' }), snapshotAt)?.recruitmentType, 'unknown')
})
