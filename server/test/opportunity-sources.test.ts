import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { mkdtemp, readdir, rm, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { Readable } from 'node:stream'
import test from 'node:test'
import { fetchStapplySlice, fetchTencent, sourceMaxBytes, stapplyManifestUrl } from '../src/opportunities/sources.js'
import { jobText, normalizeStapply, normalizeTencent, sourceDate } from '../src/opportunities/normalize.js'
import { publicAddress, validateSourceUrl, type SourceHttp } from '../src/opportunities/source-http.js'
import { verifiedSourceFile } from '../src/opportunities/source-cache.js'
import { sourceResponseLimit, stapplyPolicies, type StapplySlice } from '../src/opportunities/source-policy.js'
import { chinaLocation } from '../src/opportunities/china.js'
import { mokaCompanyNames } from '../src/opportunities/moka-companies.js'

const snapshotAt = '2026-12-01T14:30:03.258193+00:00'
const columns = ['global_id', 'url', 'title', 'company', 'ats_type', 'ats_id', 'location', 'country_iso', 'description', 'employment_type', 'salary_summary', 'salary_min', 'raw', 'fetched_at', 'is_stale'] as const
const row = (values: Record<string, string> = {}) => ({ global_id: 'jd:CaseSensitive-1', url: 'https://jobs.example.com/roles/CaseSensitive-1', title: '合成岗位', company: '合成企业', ats_type: 'jd', ats_id: 'CaseSensitive-1', location: '北京市', country_iso: 'CN', description: '普通 JD', employment_type: '', salary_summary: '', salary_min: '', raw: '', fetched_at: '2026-12-01T08:30:16.455332+00:00', is_stale: 'false', ...values })
function fixture(rows: ReturnType<typeof row>[], metadata: Record<string, unknown> = {}, slice: StapplySlice = 'jd') {
  const cell = (value: string) => `"${value.replace(/"/g, '""')}"`
  const csv = Buffer.from([columns.join(','), ...rows.map(value => columns.map(column => cell(value[column] ?? '')).join(','))].join('\r\n'), 'utf8')
  const manifest = { version: '2.0', generated_at: snapshotAt, stale_sources: {}, by_ats: { [slice]: { csv: `https://storage.stapply.ai/jobs/v1/${slice}/jobs.csv`, columns, rows: rows.length, size_bytes: csv.length, sha256: createHash('sha256').update(csv).digest('hex'), ...metadata } } }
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

test('new large channels have explicit source budgets without increasing the existing source limit', () => {
  assert.equal(sourceMaxBytes, 80 * 1024 * 1024)
  assert.equal(sourceResponseLimit(validateSourceUrl('https://storage.stapply.ai/jobs/v1/jd/jobs.csv')), sourceMaxBytes)
  assert.equal(sourceResponseLimit(validateSourceUrl('https://storage.stapply.ai/jobs/v1/moka/jobs.csv')), 144 * 1024 * 1024)
  assert.equal(sourceResponseLimit(validateSourceUrl('https://storage.stapply.ai/jobs/v1/beisen/jobs.csv')), 384 * 1024 * 1024)
  assert.equal(stapplyPolicies.beisen.maxRows, 240_000)
  assert.equal(sourceResponseLimit(validateSourceUrl('https://storage.stapply.ai/jobs/v1/wintalent/jobs.csv')), 128 * 1024 * 1024)
  assert.equal(stapplyPolicies.wintalent.maxRows, 60_000)
  assert.throws(() => validateSourceUrl('https://storage.stapply.ai/jobs/v1/all.csv'))
  assert.throws(() => validateSourceUrl('https://storage.stapply.ai/jobs/v1/not-registered/jobs.csv'))
})

test('disk-first sources work without prebuilt artifacts, reuse only verified files and repair corrupt caches', async t => {
  const directory = await mkdtemp(join(tmpdir(), 'opportunity-cache-')); t.after(() => rm(directory, { recursive: true, force: true }))
  const f = fixture([row({ ats_type: 'moka', global_id: 'moka:synthetic' })], {}, 'moka')
  const first = await fetchStapplySlice('moka', new AbortController().signal, { http: f.http, cacheDirectory: directory })
  assert.equal(first.complete, true)
  const files = await readdir(directory); assert.equal(files.length, 1); assert.ok(files[0]?.endsWith('.csv'))
  await fetchStapplySlice('moka', new AbortController().signal, { http: f.http, cacheDirectory: directory })
  assert.equal(f.calls.filter(url => url.endsWith('/jobs.csv')).length, 1)
  await writeFile(join(directory, files[0] ?? ''), Buffer.alloc(f.csv.length, 88))
  const repaired = await fetchStapplySlice('moka', new AbortController().signal, { http: f.http, cacheDirectory: directory })
  assert.equal(repaired.complete, true)
  assert.equal(f.calls.filter(url => url.endsWith('/jobs.csv')).length, 2)
  assert.equal((await readdir(directory)).some(filename => filename.includes('.partial')), false)
})

test('interrupted snapshots resume at the first unwritten byte and reject an unrelated range without replacing the last good cache', async t => {
  const directory = await mkdtemp(join(tmpdir(), 'opportunity-resume-')); t.after(() => rm(directory, { recursive: true, force: true }))
  const csv = Buffer.from('岗位,地区\n测试工程师,北京\n')
  const metadata = { csv: 'https://storage.stapply.ai/jobs/v1/beisen/jobs.csv', size_bytes: csv.length, sha256: createHash('sha256').update(csv).digest('hex') }
  const signal = new AbortController().signal
  for (const valid of [true, false]) {
    let requests = 0
    const http: SourceHttp = async (_url, { range, maxBytes }) => {
      if (++requests === 1) {
        assert.equal(range, undefined)
        return { body: Readable.from([csv.subarray(0, 4)]), status: 200, contentLength: csv.length }
      }
      assert.deepEqual(range, { start: 4, end: csv.length - 1 })
      assert.equal(maxBytes, csv.length - 4)
      return { body: Readable.from([csv.subarray(4)]), status: 206, contentLength: csv.length - 4,
        contentRange: `bytes ${valid ? 4 : 0}-${csv.length - 1}/${csv.length}` }
    }
    if (valid) await verifiedSourceFile('beisen', metadata, signal, http, directory)
    else await assert.rejects(verifiedSourceFile('beisen', { ...metadata, sha256: 'a'.repeat(64) }, signal, http, directory), { code: 'job_source_integrity' })
    assert.equal(requests, 2)
    assert.deepEqual(await readdir(directory), [`beisen-${metadata.sha256}.csv`])
  }
})

test('a failed large-file checksum leaves neither a usable cache file nor partial files', async t => {
  const directory = await mkdtemp(join(tmpdir(), 'opportunity-cache-bad-')); t.after(() => rm(directory, { recursive: true, force: true }))
  const f = fixture([row({ ats_type: 'beisen', global_id: 'beisen:synthetic' })], { sha256: '0'.repeat(64) }, 'beisen')
  await assert.rejects(fetchStapplySlice('beisen', new AbortController().signal, { http: f.http, cacheDirectory: directory }), { code: 'job_source_integrity' })
  assert.deepEqual(await readdir(directory), [])
})

test('mixed or contradictory location evidence is retained and cannot leak into the China catalog', () => {
  const mixed = normalizeStapply(row({ country_iso: '', location: '北京, Singapore' }), snapshotAt)
  assert.ok(mixed); assert.deepEqual(mixed.locations, ['北京, Singapore']); assert.equal(mixed.country, '')
  assert.equal(chinaLocation(mixed.country, mixed.locations).eligible, false)
  const conflict = normalizeStapply({ ...row({ country_iso: 'CN', location: '北京' }), locations: JSON.stringify([{ city: 'Beijing', country_iso: 'US' }]) }, snapshotAt)
  assert.ok(conflict); assert.equal(conflict.country, 'CN'); assert.ok(conflict.locations.includes('US'))
  assert.equal(chinaLocation(conflict.country, conflict.locations).eligible, false)
  const domestic = normalizeStapply(row({ country_iso: '', location: '北京市、杭州市' }), snapshotAt)
  assert.ok(domestic); assert.equal(domestic.country, 'CN'); assert.equal(chinaLocation(domestic.country, domestic.locations).eligible, true)
})

test('Moka hash jobs, Beisen jobAdId and Hotjob postId retain real detail links and explicit recruitment labels', () => {
  const moka = normalizeStapply(row({ ats_type: 'moka', url: 'https://app.mokahr.com/campus-recruitment/example/123#/job/abc', raw: JSON.stringify({ hireMode: 2 }) }), snapshotAt)
  assert.equal(moka?.sourceLinkKind, 'detail'); assert.equal(moka?.recruitmentType, 'campus')
  const url = 'https://example.zhiye.com/portal/detail?jobAdId=AbC-123'
  const beisen = normalizeStapply(row({ ats_type: 'beisen', url: encodeURIComponent(url), raw: JSON.stringify({ category: '社会招聘' }) }), snapshotAt)
  assert.equal(beisen?.sourceUrl, url); assert.equal(beisen?.sourceLinkKind, 'detail'); assert.equal(beisen?.recruitmentType, 'social')
  const hotjob = normalizeStapply(row({ ats_type: 'wintalent', url: 'https://example.hotjob.cn/portal/detail?postId=abc', raw: JSON.stringify({ recruit_type: '1', project_name: '2027届校招' }) }), snapshotAt)
  assert.equal(hotjob?.sourceLinkKind, 'detail'); assert.equal(hotjob?.recruitmentType, 'campus')
  assert.equal(normalizeStapply(row({ ats_type: 'beisen', url: encodeURIComponent('https://user:secret@example.zhiye.com/job/1') }), snapshotAt), null)
  assert.equal(jobText('正文\u0012\u0000\u0003\u0000\n第二行'), '正文\n第二行')
})

test('explicit internship roles override campus portals without mislabeling internship recruiting managers', () => {
  const url = 'https://app.mokahr.com/campus-recruitment/example/123#/job/abc'
  for (const title of ['招聘实习生-杭州', '后端开发实习生', '【校招】市场实习生（杭州）', 'Data Engineering Intern - Shanghai', '人力资源实习生（招聘方向）', '实习生（管理类）']) {
    assert.equal(normalizeStapply(row({ ats_type: 'moka', url, title }), snapshotAt)?.recruitmentType, 'internship', title)
  }
  for (const title of ['实习生招聘负责人', '实习生导师', '实习生管理岗', '招聘实习生项目负责人', '实习生-招聘负责人', '实习生（导师）']) {
    assert.equal(normalizeStapply(row({ ats_type: 'moka', url, title }), snapshotAt)?.recruitmentType, 'campus', title)
  }
})

test('verified Moka companies join exact portals on cold and warm syncs, never ambiguous tenant names', async t => {
  const directory = await mkdtemp(join(tmpdir(), 'opportunity-names-')); t.after(() => rm(directory, { recursive: true, force: true }))
  const url = 'https://app.mokahr.com/social-recruitment/trip/70415'
  const f = fixture([row({ ats_type: 'moka', company: 'trip', url: `${url}#/job/abc` })], {}, 'moka')
  const inventory = Buffer.from('name,slug,url\r\nTrip.com Group,trip/70415,' + url + '\r\n携程校园,trip/37757/campus,https://app.mokahr.com/campus-recruitment/trip/37757\r\nA,ambiguous/1,https://app.mokahr.com/social-recruitment/ambiguous/1\r\nB,ambiguous/1,https://app.mokahr.com/social-recruitment/ambiguous/1\r\nTesla APAC,hire-r1/tesla/100004142,https://hire-r1.mokahr.com/social-recruitment/tesla/100004142\r\n')
  const metadata = { csv: 'https://storage.stapply.ai/jobs/v1/moka/companies.csv', rows: 5, size_bytes: inventory.length, sha256: createHash('sha256').update(inventory).digest('hex') }
  Object.assign(f.manifest, { by_ats_companies: { moka: metadata } })
  let inventories = 0
  const http: SourceHttp = async (url, options) => {
    if (url.endsWith('/companies.csv')) { inventories++; return { status: 200, contentLength: inventory.length, body: Readable.from([inventory.subarray(0, 103), inventory.subarray(103)]) } }
    return f.http(url, options)
  }
  for (let run = 0; run < 2; run++) {
    const snapshot = await fetchStapplySlice('moka', new AbortController().signal, { http, cacheDirectory: directory })
    assert.equal(snapshot.complete, true); assert.equal(snapshot.jobs[0]?.company, 'Trip.com Group')
  }
  assert.equal(inventories, 2); assert.equal(f.calls.filter(url => url.endsWith('/jobs.csv')).length, 1)
  const resolve = await mokaCompanyNames(f.manifest, new AbortController().signal, http)
  assert.equal(resolve?.('trip', 'https://app.mokahr.com/campus-recruitment/trip/37757#/job/x'), '携程校园')
  assert.equal(resolve?.('trip', 'https://app.mokahr.com/social-recruitment/trip/999#/job/x'), 'trip')
  assert.equal(resolve?.('ambiguous', 'https://app.mokahr.com/social-recruitment/ambiguous/1#/job/x'), 'ambiguous')
  assert.equal(resolve?.('原本的正式企业名', url), '原本的正式企业名')
  assert.equal(resolve?.('tesla', 'https://hire-r1.mokahr.com/social-recruitment/tesla/100004142#/job/x'), 'Tesla APAC')
  for (const changes of [{ sha256: '0'.repeat(64) }, { rows: 6 }, { size_bytes: inventory.length + 1 }, { csv: 'https://evil.invalid/companies.csv' }]) {
    const manifest = { by_ats_companies: { moka: { ...metadata, ...changes } } }
    await assert.rejects(mokaCompanyNames(manifest, new AbortController().signal, http), { code: 'job_source_companies' })
  }
  const wrongColumns = Buffer.from(inventory.toString().replace('name,slug,url', 'name,tenant,url'))
  const wrongMetadata = { ...metadata, size_bytes: wrongColumns.length, sha256: createHash('sha256').update(wrongColumns).digest('hex') }
  const wrongHttp: SourceHttp = async () => ({ status: 200, contentLength: wrongColumns.length, body: Readable.from([wrongColumns]) })
  await assert.rejects(mokaCompanyNames({ by_ats_companies: { moka: wrongMetadata } }, new AbortController().signal, wrongHttp), { code: 'job_source_companies' })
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
  for (const metadata of [{ rows: 60_001 }, { size_bytes: 128 * 1024 * 1024 + 1 }]) {
    const hotjob = fixture([], metadata, 'wintalent')
    await assert.rejects(fetchStapplySlice('wintalent', new AbortController().signal, { http: hotjob.http }),
      { code: 'job_source_manifest', message: /超出该来源上限（60000 行、134217728 字节）/ })
    assert.deepEqual(hotjob.calls, [stapplyManifestUrl])
  }
})

test('source DNS backs off on transient failures, pins only a fully public answer and respects cancellation', async () => {
  const url = validateSourceUrl(stapplyManifestUrl), controller = new AbortController()
  const allowed = { address: '8.8.8.8', family: 4 }, blocked = { address: '198.18.0.1', family: 4 }
  let calls = 0
  assert.deepEqual(await publicAddress(url, controller.signal, async () => {
    if (++calls === 1) throw Object.assign(new Error('temporary name lookup failure'), { code: 'EAI_AGAIN' })
    return calls === 2 ? [blocked, allowed] : [allowed]
  }), allowed)
  assert.equal(calls, 3)
  calls = 0
  await assert.rejects(publicAddress(url, controller.signal, async () => { calls++; return [allowed, blocked] }), { code: 'job_source_address' })
  assert.equal(calls, 4)
  const pending = publicAddress(url, controller.signal, async () => { calls++; return [blocked] })
  controller.abort()
  await assert.rejects(pending, { name: 'AbortError' })
  assert.equal(calls, 5)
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
