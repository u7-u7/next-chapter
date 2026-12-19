import test from 'node:test'
import assert from 'node:assert/strict'
import { runInNewContext } from 'node:vm'
import { fields, fieldValue, parseProfile } from '../../browser-extension/profile.js'

const { siteFor } = await import(new URL('../../browser-extension/sites.js', import.meta.url).href)
const { currentForm } = await import(new URL('../../browser-extension/form.js', import.meta.url).href)

test('adapter selection is bound to the exact host and application path', () => {
  assert.equal(siteFor('https://jobs.lever.co/org/abc/apply').id, 'lever')
  assert.equal(siteFor('https://job-boards.greenhouse.io/org/jobs/123').id, 'greenhouse')
  assert.equal(siteFor('https://example.jobs.feishu.cn/resume').id, 'feishu')
  assert.equal(siteFor('https://example.zhiye.com/apply').id, 'beisen')
  for (const url of ['https://jobs.lever.co/org/abc', 'https://example.zhiye.com.evil.test/apply',
    'https://fakejobs.feishu.cn/resume', 'http://jobs.lever.co/org/abc/apply']) assert.equal(siteFor(url), null)
})

test('names are explicit and profile links must point to the intended service', () => {
  const profile = parseProfile('姓名：林晓\nFirst Name: 晓\nGitHub URL: https://github.com/demo\nLinkedIn 主页：https://www.linkedin.com/in/example')
  assert.equal(profile.get('名字'), '晓')
  assert(!profile.has('姓氏'))
  assert.equal(profile.get('GitHub 主页'), 'https://github.com/demo')
  assert.equal(profile.get('LinkedIn 主页'), 'https://www.linkedin.com/in/example')
  assert.equal(parseProfile('姓氏：林\nLast Name: Chen\nGitHub: https://github.com.evil.test/example\nLinkedIn: https://linkedin.com/in/example?secret=abc').size, 0)
})

// Execute the serialized function as Chrome does. No real browsing or site access in CI.
function fixture(url: string, label: string, id: string, autocomplete = '', type = 'text') {
  const location = new URL(url), events: string[] = []
  const form = { id: 'application-form', action: url, getAttribute: () => null, querySelector: () => null, elements: [] as unknown[] }
  const input = {
    form, type, selectedIndex: -1, options: [{ index: 0, label: '杭州', value: 'hz', matches: () => false }], tabIndex: 0, id, name: id, value: '', validity: { valid: true }, isConnected: true,
    getAttribute: (key: string) => key === 'autocomplete' ? autocomplete : null,
    labels: [{ innerText: label }], matches: () => false, closest: () => null,
    getBoundingClientRect: () => ({ left: 0, top: 0, width: 180, height: 32 }),
    dispatchEvent: (event: Event) => events.push(event.type),
  }
  form.elements.push(input)
  const document = { title: 'Engineering', querySelectorAll: () => [input], elementFromPoint: () => input }
  const window = {}
  const detect = runInNewContext('(' + currentForm.toString() + ')', {
    window: Object.assign(window, { top: window }), location, document, crypto, URL, Event, setTimeout: () => {},
    getComputedStyle: () => ({ visibility: 'visible', opacity: '1', clipPath: 'none' }),
  })
  const args = { origin: location.origin, token: crypto.randomUUID(), site: siteFor(url).id, fields }
  const rows = detect(args).rows
  const apply = (notify = false, value = 'Lin') => detect({ ...args, notify, selected: [{ id: rows[0].id, value }] })
  return { input, events, rows, apply }
}

test('Lever symbols, Greenhouse name parts and controlled input notifications require explicit selection', () => {
  const lever = fixture('https://jobs.lever.co/org/abc/apply', 'Full name✱', 'name')
  assert.equal(lever.rows[0].key, '姓名')
  assert.equal(lever.input.value, '')
  assert.equal(lever.apply().count, 1)
  assert.deepEqual(lever.events, [])
  assert.equal(lever.apply(), null)
  const greenhouse = fixture('https://job-boards.greenhouse.io/org/jobs/123', 'Last Name*', 'last_name', 'family-name')
  assert.equal(greenhouse.rows[0].key, '姓氏')
  assert.equal(greenhouse.apply(true).count, 1)
  assert.deepEqual(greenhouse.events, ['input'])
})

test('graduation previews preserve date precision and never invent a day', () => {
  const url = 'https://job-boards.greenhouse.io/org/jobs/123'
  const month = fixture(url, 'Graduation Date', 'grad', '', 'month')
  const date = fixture(url, 'Graduation Date', 'grad', '', 'date')
  const partial = parseProfile('毕业时间：2025-06'), full = parseProfile('毕业时间：2025-06-20')
  assert.equal(fieldValue(partial, date.rows[0]), undefined)
  assert.equal(date.apply(true, '2025-06').count, 0)
  assert.equal(date.input.value, '')
  assert.equal(fieldValue(full, date.rows[0]), '2025-06-20')
  assert.equal(fieldValue(partial, month.rows[0]), '2025-06')
  assert.equal(month.apply(false, fieldValue(full, month.rows[0])).count, 1)
  assert.equal(month.input.value, '2025-06')
})

test('select notifications use change only when explicitly enabled', () => {
  for (const notify of [false, true]) {
    const city = fixture('https://job-boards.greenhouse.io/org/jobs/123', 'City', 'city', '', 'select-one')
    assert.equal(city.apply(notify, '杭州').count, 1)
    assert.equal(city.input.selectedIndex, 0)
    assert.deepEqual(city.events, notify ? ['change'] : [])
  }
})

test('inconsistent fields, edited values and replaced identifiers are never overwritten', () => {
  const url = 'https://job-boards.greenhouse.io/org/jobs/123'
  assert.equal(fixture(url, 'First Name', 'last_name').rows.length, 0)
  const changed = fixture(url, 'First Name', 'first_name')
  changed.input.value = 'new value'
  assert.equal(changed.apply(true).count, 0)
  assert.equal(changed.input.value, 'new value')
  const renamed = fixture(url, 'First Name', 'first_name')
  renamed.input.id = 'other'
  assert.equal(renamed.apply(true).count, 0)
})
