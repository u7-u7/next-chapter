import assert from 'node:assert/strict'
import test from 'node:test'
import { Readable } from 'node:stream'
import { fetchGreenhouse, fetchSmartBoard } from '../src/opportunities/source-employers.js'
import { validateSourceUrl, type SourceHttp } from '../src/opportunities/source-http.js'
import { greenhouseEndpoint, smartEndpoint, smartList } from '../src/opportunities/source-policy.js'
import { normalizeStapply } from '../src/opportunities/normalize.js'
import { chinaLocation } from '../src/opportunities/china.js'

function fixture(read: (url: string) => unknown): SourceHttp {
  return async url => {
    validateSourceUrl(url)
    const bytes = Buffer.from(JSON.stringify(read(url)))
    return { status: 200, contentLength: bytes.length, body: Readable.from([bytes]) }
  }
}
const signal = new AbortController().signal

test('registered boards permit only public lists and selected numeric details', () => {
  assert.ok(validateSourceUrl(greenhouseEndpoint('duolingo')))
  assert.ok(validateSourceUrl(smartList('bosch', 3900)))
  for (const address of [
    greenhouseEndpoint('riotgames') + '&private=true', greenhouseEndpoint('riotgames').replace('riotgames', 'other'),
    smartList('bosch', 1), smartList('bosch', 4000), smartList('hmgroup', 0) + '&destination=INTERNAL',
    smartEndpoint('hmgroup') + '/12?redirect=true', smartEndpoint('bosch') + '/12',
  ]) assert.throws(() => validateSourceUrl(address))
})

test('Greenhouse retries a refused connection and an interrupted body, not invalid data or caller cancellation', async () => {
  const response = fixture(() => ({ meta: { total: 0 }, jobs: [] }))
  let calls = 0
  const result = await fetchGreenhouse('riotgames', signal, async (url, options) => {
    assert.equal(url, greenhouseEndpoint('riotgames'))
    assert.equal(options.maxBytes, 4 * 1024 * 1024)
    if (++calls === 1) throw Object.assign(new Error('connection'), { code: 'ECONNREFUSED' })
    if (calls === 2) {
      const body = Readable.from((async function * () {
        yield Buffer.from('{"partial":')
        throw Object.assign(new Error('interrupted'), { code: 'job_source_interrupted' })
      })())
      return { status: 200, contentLength: null, body }
    }
    return response(url, options)
  })
  assert.equal(calls, 3)
  assert.equal(result.receivedCount, 0)
  assert.equal(result.complete, false)
  await assert.rejects(fetchGreenhouse('duolingo', signal, async () => {
    calls++
    return { status: 200, contentLength: null, body: Readable.from(['invalid JSON']) }
  }), { code: 'job_source_json' })
  assert.equal(calls, 4)
  const stop = new AbortController()
  await assert.rejects(fetchGreenhouse('duolingo', stop.signal, async () => {
    calls++
    stop.abort()
    throw new DOMException('slow', 'TimeoutError')
  }), { name: 'AbortError' })
  assert.equal(calls, 5)
})

test('Greenhouse decodes escaped markup once, retains provenance and rejects wrong-host links and duplicates', async () => {
  const row = { id: 13, title: '产品设计师', absolute_url: 'https://careers.duolingo.com/jobs/13?gh_jid=13',
    location: { name: 'Beijing, China' }, content: '&lt;p&gt;工作职责&lt;/p&gt;&lt;script&gt;ignore()&lt;/script&gt;',
    metadata: [{ name: 'Req Type', value: 'University - New Grad' }] }
  const read = (jobs: unknown[]) => fetchGreenhouse('duolingo', signal, fixture(() => ({ meta: { total: jobs.length }, jobs })))
  const result = await read([row])
  assert.equal(result.complete, true)
  const job = result.jobs[0]!
  assert.equal(job.description, '工作职责')
  assert.equal(job.recruitmentType, 'campus')
  assert.equal(job.sourceUrl, row.absolute_url)
  assert.deepEqual(chinaLocation(job.country, job.locations).cities, ['北京'])
  const partial = await read([row, row, { ...row, id: 14, absolute_url: 'https://wrong.invalid/?gh_jid=14' }])
  assert.equal(partial.complete, false)
  assert.equal(partial.jobs.length, 1)
  assert.equal((await read([])).complete, false)
})

const posting = (id: number, board = 'HMGroup') => ({
  id: String(id), visibility: 'PUBLIC', company: { name: '测试企业', identifier: board },
  name: 'Marketing Intern', location: { country: 'cn', city: 'Suzhou', region: 'Jiangsu' },
  typeOfEmployment: { id: 'intern' }, ref: 'https://wrong.invalid/private',
})
const page = (content: unknown[], offset = 0, totalFound = content.length) => ({ offset, limit: 100, totalFound, content })
test('SmartRecruiters does not follow ref or request private jobs, and a mismatched detail fails closed', async () => {
  const row = posting(22)
  const calls: string[] = []
  const read = (id: string) => fetchSmartBoard('hmgroup', signal, fixture(url => {
    calls.push(url)
    if (url === smartList('hmgroup', 0)) return page([row, { ...posting(23), visibility: 'INTERNAL' }, { ...posting(24), location: { country: 'us' } }])
    return { ...row, id, active: true, jobAd: { sections: { jobDescription: { text: '<p>市场研究</p>' }, qualifications: { text: '数据分析' } } } }
  }))
  const result = await read('22'), job = result.jobs[0]!
  assert.equal(result.complete, false)
  assert.deepEqual(calls, [smartList('hmgroup', 0), smartEndpoint('hmgroup') + '/22'])
  assert.equal(job.description, '市场研究')
  assert.equal(job.requirements, '数据分析')
  assert.equal(job.recruitmentType, 'internship')
  assert.deepEqual(chinaLocation(job.country, job.locations).cities, ['苏州'])
  await assert.rejects(read('23'), { code: 'job_source_board' })
})

test('a changing first page of a multi-page employer cannot mark absent jobs missing', async () => {
  const full = Array.from({ length: 100 }, (_, i) => posting(i, 'BoschGroup'))
  let requests = 0
  const result = await fetchSmartBoard('bosch', signal, fixture(url => {
    requests++
    if (url === smartList('bosch', 100)) return page([posting(100, 'BoschGroup')], 100, 101)
    return page(requests === 1 ? full : [...full].reverse(), 0, 101)
  }))
  assert.equal(requests, 3)
  assert.equal(result.jobs.length, 101)
  assert.equal(result.complete, false)
  assert.equal(result.jobs[0]?.description, '')
})

test('Google ID-plus-slug links and explicit intern titles are recognized', () => {
  const job = normalizeStapply({ ats_type: 'google', ats_id: '123', global_id: 'google:123',
    company: 'Google', title: 'Business Intern, 2027', location: 'Shanghai, China',
    url: 'https://www.google.com/about/careers/applications/jobs/results/123-business-intern' }, null)
  assert.equal(job?.sourceLinkKind, 'detail')
  assert.equal(job?.recruitmentType, 'internship')
})
