import assert from 'node:assert/strict'
import { test } from 'node:test'
import { readFileSync } from 'node:fs'
import { applicationFields, itemFields, emptyApplication, emptyApplicationItem, createIntent, validApplicationTime, knownWriteFailure, transitionApplicationSelection, displayApplicationTime, applicationItemKindLabel, applicationItemStatusLabel, applicationItemTimeNotice } from './applications'
import * as applicationHelpers from './applications'
import { fixture, flush } from '../../test-utils/vueFixture'
import { applicationStages, stageLabels, type ApplicationPage } from '../../types/careerApplications'
const source = (name: string) => readFileSync(new URL(name, import.meta.url), 'utf8')
test('application fields only project editable fields and preserve user text', () => {
 const value = { ...emptyApplication(), company: ' 公司 ', role: '开发', notes: 'a\nb', id: 'private-id', revision: 8 }
 assert.deepEqual(applicationFields(value), { company: ' 公司 ', role: '开发', city: '', notes: 'a\nb', stage: 'saved', applied_at: null })
})
test('item fields project only matching kind without IDs or conflicting nested payloads', () => {
 const todo = { ...emptyApplicationItem('todo'), interview: { starts_at: 'bad', ends_at: 'bad', timezone: 'bad', location: '', status: 'scheduled' as const } }
 assert.deepEqual(itemFields(todo), { kind: 'todo', title: '', notes: '', todo: { due_at: null, status: 'open' } })
 assert.equal(emptyApplicationItem('interview').interview?.timezone, 'Asia/Shanghai')
 assert.equal(emptyApplicationItem('offer').offer?.status, 'pending')
})
test('intent clones mutable text and nested items and retains supplied stable UUID', () => {
 const original = emptyApplicationItem('offer'), intent = createIntent(original, '00000000-0000-4000-8000-000000000001')
 original.offer!.details = 'changed'
 assert.equal(intent.fields.offer!.details, '')
 assert.equal(intent.key, '00000000-0000-4000-8000-000000000001')
})
test('timestamps require explicit absolute offset rather than locale inference', () => {
 for (const value of [null, '', '2026-10-30T15:00:00+08:00', '2026-10-30T07:00:00Z', '2026-10-30T07:00:00.123456Z']) assert.equal(validApplicationTime(value), true)
 for (const value of ['2026-10-30T15:00', '2026-10-30T15:00:00', 'today', '2026-99-30T07:00:00Z']) assert.equal(validApplicationTime(value), false)
})
test('uncertain transport/server failures are not treated as known write rejection', () => {
 assert.equal(knownWriteFailure({ status: 409 }), true)
 assert.equal(knownWriteFailure({ $httpStatus: 422 }), true)
 assert.equal(knownWriteFailure({ status: 503 }), false)
 assert.equal(knownWriteFailure(new Error('network')), false)
})
test('all stages have keyboard selection and independently paged Kanban columns', () => {
 assert.equal(applicationStages.length, 7)
 const page = source('./CareerApplications.vue')
 assert.match(page, /applicationStages\.map/)
 assert.match(page, /调整阶段（需确认保存）/)
 assert.match(page, /draft\.value\.stage = stage/)
 assert.match(page, /columns\[stage\]\.total/)
 assert.match(page, /拖动仅打开待确认草稿/)
})
test('scope and late-response guards clear private states and prevent unknown automatic retries', () => {
 const page = source('./CareerApplications.vue'), item = source('./CareerApplicationItems.vue')
 for (const s of [page, item]) { assert.match(s, /current !== epoch|current === epoch/); assert.match(s, /pending\.value!\.key/); assert.match(s, /unknown\.value = !knownWriteFailure/); assert.match(s, /read\.cancel\(\)/) }
 assert.match(page, /onBeforeRouteLeave\(allowLeave\)/)
 assert.match(page, /useCareerScope\(clear\)/)
 assert.match(page, /!itemBusy\.value/)
 assert.match(item, /props\.applicationId/)
})
test('API is scoped, writes are CAS, deletes send JSON and all IDs encoded', () => {
 const api = source('../../api/careerApplications.ts')
 assert.match(api, /careerScoped\(scope/); assert.match(api, /careerRequestConfig\(scope/)
 assert.match(api, /encodeURIComponent\(id\)/); assert.match(api, /encodeURIComponent\(itemId\)/)
 assert.match(api, /'delete', path\(id\), \{ expected_revision: revision \}/)
 assert.match(api, /idempotency_key: key/)
 assert.doesNotMatch(api, /fetch\(|localStorage\.setItem/)
})

test('declining selection leaves same-row stage draft, delete prompt and read untouched', () => {
 const state = { stage: 'saved', deleting: true, readCancelled: false }
 const accepted = transitionApplicationSelection(() => false, () => { state.deleting = false; state.readCancelled = true }, () => { state.stage = 'offer' })
 assert.equal(accepted, false)
 assert.deepEqual(state, { stage: 'saved', deleting: true, readCancelled: false })
})
test('accepted selection clears stale detail/delete/intent before new selection', () => {
 const state = { detail: 'old', deleting: true, intent: 'old-key', selected: '' }
 const order: string[] = []
 assert.equal(transitionApplicationSelection(() => true, () => { order.push('abort-old-read'); state.detail = ''; state.deleting = false; state.intent = '' }, () => { order.push('new-selection'); state.selected = 'new' }), true)
 assert.deepEqual(order, ['abort-old-read', 'new-selection'])
 assert.deepEqual(state, { detail: '', deleting: false, intent: '', selected: 'new' })
})

test('interview time uses explicit record zone while ordinary timestamps retain their offset', () => {
 const displayed = displayApplicationTime('2026-10-30T07:00:00Z', 'Asia/Shanghai')
 assert.match(displayed, /15:00:00/)
 assert.match(displayed, /Asia\/Shanghai/)
 assert.match(displayApplicationTime('2026-10-30T07:00:00Z'), /UTC，原记录时间/)
 assert.match(displayApplicationTime('2026-10-30T15:00:00+08:00'), /UTC\+08:00/)
 assert.equal(displayApplicationTime(null), '未设时间')
})
test('unsupported timezone preserves original absolute timestamp with explicit warning', () => {
 const raw = '2026-10-30T07:00:00Z'
 for (const zone of ['Not/AZone', 'Local', '+08:00']) {
  const displayed = displayApplicationTime(raw, zone)
  assert.ok(displayed.startsWith(raw))
  assert.match(displayed, /未转换为本机时区/)
 }
 assert.match(displayApplicationTime('bad', 'Asia/Shanghai'), /保留原值/)
})
test('DST overlap displays distinct absolute offsets rather than ambiguous local guesses', () => {
 const first = displayApplicationTime('2026-11-01T05:30:00Z', 'America/New_York')
 const second = displayApplicationTime('2026-11-01T06:30:00Z', 'America/New_York')
 assert.match(first, /01:30:00/); assert.match(second, /01:30:00/)
 assert.match(first, /GMT-04:00/); assert.match(second, /GMT-05:00/)
 assert.notEqual(first, second)
})
test('manual item kinds and statuses have Chinese labels and safe unknown states', () => {
 assert.equal(applicationItemKindLabel('interview'), '面试')
 assert.equal(applicationItemKindLabel('todo'), '待办')
 assert.equal(applicationItemKindLabel('unknown'), '未知事项类型')
 assert.equal(applicationItemStatusLabel(emptyApplicationItem('interview')), '已安排')
 assert.equal(applicationItemStatusLabel(emptyApplicationItem('offer')), '待决定')
 assert.equal(applicationItemStatusLabel(emptyApplicationItem('todo')), '待办')
})

test('deadline hints respect exact instants, offsets, 24-hour boundary and manual terminal statuses', () => {
 const now = Date.parse('2026-11-04T08:00:00Z'), item = emptyApplicationItem('todo')
 for (const value of ['2026-11-04T08:00:00Z', '2026-11-04T16:00:00+08:00', '2026-11-03T08:00:00Z']) {
  item.todo!.due_at = value; assert.match(applicationItemTimeNotice(item, now), /已到截止时间/); assert.equal(item.todo!.status, 'open')
 }
 item.todo!.due_at = '2026-11-05T08:00:00Z'; assert.match(applicationItemTimeNotice(item, now), /24 小时内/)
 item.todo!.due_at = '2026-11-05T08:00:01Z'; assert.equal(applicationItemTimeNotice(item, now), '')
 item.todo!.due_at = '2026-11-03T08:00:00Z'
 for (const status of ['done','cancelled'] as const) { item.todo!.status = status; assert.equal(applicationItemTimeNotice(item, now), '') }
 const offer = emptyApplicationItem('offer'); offer.offer!.deadline = '2026-11-03T08:00:00Z'; assert.match(applicationItemTimeNotice(offer, now), /Offer已到/); assert.equal(offer.offer!.status, 'pending')
 for (const status of ['accepted','declined','expired'] as const) { offer.offer!.status = status; assert.equal(applicationItemTimeNotice(offer, now), '') }
})
test('interview hints distinguish upcoming, current and elapsed windows without claiming completion', () => {
 const item = emptyApplicationItem('interview'); item.interview!.starts_at = '2026-11-04T15:00:00+08:00'; item.interview!.ends_at = '2026-11-04T16:00:00+08:00'
 assert.match(applicationItemTimeNotice(item, Date.parse('2026-11-04T06:59:59Z')), /24 小时内开始/)
 assert.match(applicationItemTimeNotice(item, Date.parse('2026-11-04T07:00:00Z')), /已到面试时间/)
 assert.match(applicationItemTimeNotice(item, Date.parse('2026-11-04T08:00:00Z')), /未自动标记完成/); assert.equal(item.interview!.status, 'scheduled')
 for (const status of ['completed','cancelled'] as const) { item.interview!.status = status; assert.equal(applicationItemTimeNotice(item, Date.parse('2026-11-04T08:00:00Z')), '') }
})
test('unknown, missing and timezone-free dates cannot create misleading deadline hints', () => {
 const item = emptyApplicationItem('todo'), now = Date.parse('2026-11-04T08:00:00Z')
 for (const value of [null, '', 'bad', '2026-11-04T07:00:00']) { item.todo!.due_at = value; assert.equal(applicationItemTimeNotice(item, now), '') }
 item.todo!.due_at = '2026-11-04T07:00:00Z'; assert.equal(applicationItemTimeNotice(item, NaN), '')
 assert.equal(applicationItemTimeNotice(emptyApplicationItem('interview'), now), '')
})

test('mounted deadline clock refreshes derived hints, performs reads only and stops on unmount', async t => {
 const handle = setInterval(() => {}, 60000); clearInterval(handle)
 let tick: () => void = () => assert.fail('clock was not registered'), cleared = 0, reads = 0
 t.mock.method(globalThis, 'setInterval', (callback: () => void, delay: number) => { tick = callback; assert.equal(delay, 60000); return handle })
 t.mock.method(globalThis, 'clearInterval', (value: unknown) => { assert.equal(value, handle); cleared++ })
 const f = fixture(t), row = { ...emptyApplicationItem('todo'), id: 'synthetic-item', application_id: 'synthetic-application', revision: 1, created_at: '', updated_at: '' }
 row.todo!.due_at = '2026-11-03T08:00:00Z'
 const client = { items: async () => { reads++; return { success: true, data: [row], total: 1 } }, history: async () => { reads++; return { success: true, data: [], total: 0 } } }
 const { vm, close } = f.component(new URL('./CareerApplicationItems.vue', import.meta.url), { '@/api/careerApplications': { careerApplicationsClient: () => client }, './applications': applicationHelpers }, { applicationId: 'synthetic-application', scope: { ensureCurrent: () => true } })
 await flush(); vm.now = Date.parse('2026-11-04T08:00:00Z'); assert.match(vm.timeNotices.get(row.id), /已到截止时间/)
 vm.rows[0].todo.status = 'done'; await flush(); assert.equal(vm.timeNotices.get(row.id), '')
 vm.now = 0; tick(); assert.ok(vm.now > 0); assert.equal(reads, 2)
 close(); assert.equal(cleared, 1)
})

test('deleting the only item on a last page returns to a valid page without resetting history', async t => {
 const f = fixture(t)
 const items = Array.from({ length: 21 }, (_, i) => ({ ...emptyApplicationItem('todo'), id: `synthetic-item-${i}`, application_id: 'synthetic-application', revision: 1, created_at: '', updated_at: '' }))
 let historyCount = 21
 const itemReads: number[] = []
 const client = {
  items: async (_id: string, offset: number) => { itemReads.push(offset); return { success: true, data: items.slice(offset, offset + 20), total: items.length } },
  history: async (_id: string, offset: number) => ({ success: true, data: Array.from({ length: historyCount }, (_, id) => ({ id: String(id) })).slice(offset, offset + 20), total: historyCount }),
  removeItem: async (_app: string, id: string) => { items.splice(items.findIndex(item => item.id === id), 1); historyCount++; return { success: true, data: null } },
 }
 const { vm } = f.component(new URL('./CareerApplicationItems.vue', import.meta.url), { '@/api/careerApplications': { careerApplicationsClient: () => client }, './applications': applicationHelpers }, { applicationId: 'synthetic-application', scope: { ensureCurrent: () => true } })
 await flush(); vm.offset = 20; vm.eventOffset = 20; await vm.load()
 assert.equal(vm.rows.length, 1)
 vm.deleting = vm.rows[0]; await vm.remove()
 assert.equal(vm.offset, 0); assert.equal(vm.rows.length, 20)
 assert.equal(vm.eventOffset, 20); assert.equal(vm.events.length, 2)
 assert.deepEqual(itemReads, [0, 20, 20, 0])
})

test('list refresh after deletion returns from an invalid last page', async t => {
 const f = fixture(t)
 let count = 21
 const client = {
  list: async (_stage: string, offset: number) => ({ success: true, data: Array.from({ length: count }, (_, id) => ({ ...emptyApplication(), id: String(id), revision: 1 })).slice(offset, offset + 20), total: count }),
  remove: async () => { count--; return { success: true, data: null } },
 }
 const { vm } = f.component(new URL('./CareerApplications.vue', import.meta.url), { '@/api/careerApplications': { careerApplicationsClient: () => client }, './applications': applicationHelpers, '@/types/careerApplications': { applicationStages, stageLabels }, 'vue-router': { onBeforeRouteLeave() {} }, './useCareerScope': { useCareerScope: () => ({ guard: { ensureCurrent: () => true }, changed: false }) } })
 await flush(); vm.offset = 20; await vm.load(); vm.deleting = vm.rows[0]; await vm.remove()
 assert.equal(vm.offset, 0); assert.equal(vm.rows.length, 20); assert.equal(vm.total, 20)
})

test('a stage move corrects only the emptied board column', async t => {
 const f = fixture(t), counts: Record<string, number> = { saved: 21, applied: 21 }
 const client = { list: async (stage: string, offset: number) => { const total = stage ? counts[stage] ?? 0 : Object.values(counts).reduce((sum, count) => sum + count, 0); return { success: true, data: Array.from({ length: total }, (_, id) => ({ id: `${stage}-${id}` })).slice(offset, offset + 20), total } } }
 const { vm } = f.component(new URL('./CareerApplications.vue', import.meta.url), { '@/api/careerApplications': { careerApplicationsClient: () => client }, './applications': applicationHelpers, '@/types/careerApplications': { applicationStages, stageLabels }, 'vue-router': { onBeforeRouteLeave() {} }, './useCareerScope': { useCareerScope: () => ({ guard: { ensureCurrent: () => true }, changed: false }) } })
 await flush(); vm.view = 'board'; vm.columns.saved.offset = 20; vm.columns.applied.offset = 20; await vm.load()
 counts.saved = 20; counts.interview = 1; await vm.load()
 assert.equal(vm.columns.saved.offset, 0); assert.equal(vm.columns.saved.rows.length, 20)
 assert.equal(vm.columns.applied.offset, 20); assert.equal(vm.columns.applied.rows.length, 1)
 assert.equal(vm.columns.interview.rows.length, 1)
})

test('pagination correction preserves a nearby page then bounds concurrent shrinking with page one', async () => {
 const offsets: number[] = [], totals = [61, 21, 0]
 const result = await applicationHelpers.readApplicationPage(async offset => { offsets.push(offset); return { success: true, data: [], total: totals.shift() ?? 0 } }, 80, () => true)
 assert.deepEqual(offsets, [80, 60, 0]); assert.equal(result?.offset, 0); assert.equal(result?.page.total, 0)
 const nearby = await applicationHelpers.readApplicationPage(async offset => ({ success: true, data: offset === 20 ? ['remaining'] : [], total: 21 }), 40, () => true)
 assert.equal(nearby?.offset, 20); assert.deepEqual(nearby?.page.data, ['remaining'])
})

test('cancelled correction does not publish late private rows or send another read, and failures stay failures', async () => {
 let current = true, calls = 0
 let release: (value: ApplicationPage<string>) => void = () => assert.fail('read not started')
 const late = applicationHelpers.readApplicationPage<string>(async () => { calls++; return new Promise<ApplicationPage<string>>(resolve => { release = resolve }) }, 20, () => current)
 current = false; release({ success: true, data: ['old-private-record'], total: 1 })
 assert.equal(await late, null); assert.equal(calls, 1)
 assert.equal(await applicationHelpers.readApplicationPage(async () => { assert.fail('cancelled read started') }, 20, () => false), null)
 await assert.rejects(applicationHelpers.readApplicationPage(async () => ({ success: false, data: [], total: 0 }), 20, () => true), /did not succeed/)
})
