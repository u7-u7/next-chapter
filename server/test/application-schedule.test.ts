import assert from 'node:assert/strict'
import test from 'node:test'
import type { Application } from '../../shared/contracts.js'
import { applicationStatusFor, emptyApplicationTracking, type ApplicationProgress, type ApplicationTracking } from '../../shared/application-tracker.js'
import { calendarFile, waitingDays, applicationMonthDays, applicationScheduleEvents, isDeadlineSoon, localDayDate, localDayKey, needsFollowUp, nextFollowUp } from '../../web/src/lib/applicationSchedule.js'

function application(progress: ApplicationProgress = 'saved', dates: Partial<ApplicationTracking> = {}, extra: Partial<Application> = {}): Application {
  const status = applicationStatusFor(progress)
  return { id: 'synthetic-application', company: '合成公司', role: '合成岗位', status, notes: '', nextAt: null, origin: null,
    tracking: { ...emptyApplicationTracking(status), progress, ...dates }, revision: 1,
    createdAt: '2026-12-01T00:00:00Z', updatedAt: '2026-12-02T00:00:00Z', ...extra }
}
function inTimezone(zone: string, check: () => void) {
  const before = process.env.TZ
  try { process.env.TZ = zone; check() }
  finally { if (before === undefined) delete process.env.TZ; else process.env.TZ = before }
}

test('deadline soon uses inclusive local dates today through +7, rather than UTC midnight or 168 hours', () => {
  for (const zone of ['Asia/Shanghai', 'America/Los_Angeles']) inTimezone(zone, () => {
    const now = new Date(2026, 11, 3, 23, 30)
    assert.equal(isDeadlineSoon(application('saved', { deadlineOn: '2026-12-03' }), now), true)
    assert.equal(isDeadlineSoon(application('saved', { deadlineOn: '2026-12-10' }), now), true)
    assert.equal(isDeadlineSoon(application('saved', { deadlineOn: '2026-12-11' }), now), false)
    assert.equal(isDeadlineSoon(application('saved', { deadlineOn: '2026-12-02' }), now), false)
    assert.equal(isDeadlineSoon(application('applied', { deadlineOn: '2026-12-03' }), now), false)
    assert.equal(isDeadlineSoon(application('saved', { deadlineOn: '2026-12-03', appliedAt: '2026-12-01T10:00:00Z' }), now), false)
    assert.equal(isDeadlineSoon(application('closed', { deadlineOn: '2026-12-03' }), now), false)
    assert.equal(isDeadlineSoon(application('saved', { deadlineOn: '2026-02-30' }), now), false)
  })
})

test('a date-only cutoff expires at the end of its local day, including a 23-hour DST day', () => inTimezone('America/Los_Angeles', () => {
  const item = application('saved', { deadlineOn: '2026-03-08' }), now = new Date('2026-03-08T18:00:00Z')
  assert.equal(nextFollowUp(item, now), Date.parse('2026-03-09T06:59:59.999Z'))
  assert.equal(needsFollowUp(item, now), false)
  assert.equal(needsFollowUp(item, new Date('2026-03-09T07:00:00Z')), true)
  assert.equal(isDeadlineSoon(item, new Date(2026, 2, 1, 23, 30)), true)
}))

test('advancing the application stage removes completed tests/interviews from unresolved follow-ups', () => {
  const now = new Date('2026-12-03T06:00:00Z'), dates = {
    assessmentAt: '2026-12-01T08:00:00Z', writtenAt: '2026-12-02T08:00:00Z',
    firstInterviewAt: '2026-12-04T08:00:00Z', secondInterviewAt: '2026-12-07T08:00:00Z', hrInterviewAt: '2026-12-09T08:00:00Z',
  }
  assert.equal(needsFollowUp(application('written', dates), now), true)
  assert.equal(needsFollowUp(application('first_interview', dates), now), false)
  assert.equal(nextFollowUp(application('first_interview', dates), now), Date.parse(dates.firstInterviewAt))
  assert.equal(nextFollowUp(application('second_interview', dates), now), Date.parse(dates.secondInterviewAt))
  assert.equal(nextFollowUp(application('hr_interview', dates), now), Date.parse(dates.hrInterviewAt))
  assert.equal(nextFollowUp(application('interview', { writtenAt: dates.writtenAt }), now), null)
})

test('awaiting feedback respects an explicit date and otherwise uses the latest occurred interview', () => {
  const now = new Date('2026-12-03T06:00:00Z'), item = application('awaiting_result', {
    firstInterviewAt: '2026-12-01T08:00:00Z', secondInterviewAt: '2026-12-02T08:00:00Z',
  })
  assert.equal(nextFollowUp(item, now), Date.parse('2026-12-02T08:00:00Z'))
  assert.equal(needsFollowUp(item, now), true)
  item.nextAt = '2026-12-05T08:00:00Z'
  assert.equal(needsFollowUp(item, now), false)
  assert.equal(nextFollowUp(item, now), Date.parse(item.nextAt))
  assert.equal(nextFollowUp(application('awaiting_result'), now), Date.parse('2026-12-02T00:00:00Z'))
})

test('explicit next steps survive an offer, while ended applications have no unresolved action', () => {
  const now = new Date('2026-12-03T06:00:00Z'), nextAt = '2026-12-02T04:00:00Z'
  assert.equal(needsFollowUp(application('verbal_offer', {}, { nextAt }), now), true)
  assert.equal(needsFollowUp(application('offer', {}, { nextAt }), now), true)
  assert.equal(nextFollowUp(application('offer'), now), null)
  assert.equal(nextFollowUp(application('written', { writtenAt: nextAt }, { status: 'offer' }), now), null)
  for (const progress of ['closed', 'rejected', 'withdrawn'] as const) assert.equal(nextFollowUp(application(progress, {}, { nextAt }), now), null)
  assert.equal(nextFollowUp(application('saved', {}, { nextAt: 'not-a-date' }), now), null)
  assert.equal(nextFollowUp(application('written', { writtenAt: '2026-02-30T08:00:00Z' }), now), null)
})

test('all same-day events remain separate, with local-day ISO conversion and literal date-only fields', () => inTimezone('Asia/Shanghai', () => {
  const dates = { appliedAt: '2026-12-03T16:30:00Z', assessmentAt: '2026-12-04T01:00:00Z', writtenAt: '2026-12-04T02:00:00Z',
    firstInterviewAt: '2026-12-04T03:00:00Z', secondInterviewAt: '2026-12-04T04:00:00Z', hrInterviewAt: '2026-12-04T05:00:00Z',
    opensOn: '2026-12-04', deadlineOn: '2026-12-04' }
  const first = application('closed', dates, { id: 'one', nextAt: '2026-12-04T06:00:00Z' }), second = { ...first, id: 'two' }
  const events = applicationScheduleEvents([first, second])
  assert.equal(events.length, 18)
  assert.equal(new Set(events.map(event => event.id)).size, 18)
  assert.ok(events.every(event => event.day === '2026-12-04'))
  assert.equal(events.filter(event => event.allDay).length, 4)
  assert.ok(events.every(event => event.application === first || event.application === second))
  assert.equal(events.find(event => event.kind === 'appliedAt')?.at, Date.parse(dates.appliedAt))
  assert.equal(applicationScheduleEvents([application('saved', { opensOn: '2026-02-30', writtenAt: 'invalid' })]).length, 0)
}))

test('Monday-first month grids cross years and leap days without duplicated or shifted local dates', () => {
  for (const zone of ['Asia/Shanghai', 'America/Los_Angeles']) inTimezone(zone, () => {
    for (const date of [new Date(2024, 1, 1), new Date(2026, 11, 1), new Date(2026, 2, 1)]) {
      const days = applicationMonthDays(date)
      assert.equal(days.length, 42)
      assert.equal(days[0]?.date.getDay(), 1)
      assert.equal(new Set(days.map(day => day.key)).size, 42)
      assert.ok(days.filter(day => day.inMonth).every(day => day.date.getMonth() === date.getMonth()))
      assert.ok(days.every(day => localDayKey(localDayDate(day.key) as Date) === day.key))
    }
    assert.ok(applicationMonthDays(new Date(2024, 1, 1)).some(day => day.key === '2024-02-29'))
    assert.ok(applicationMonthDays(new Date(2026, 11, 1)).some(day => day.key.startsWith('2027-01')))
  })
})

test('wait dates cross DST correctly and calendar exports preserve local days while escaping event text', () => inTimezone('America/Los_Angeles', () => {
  const now = new Date('2026-03-09T07:05:00Z'), at = '2026-03-08T08:05:00Z'
  const item = application('awaiting_result', { firstInterviewAt: at, secondInterviewAt: '2026-03-12T08:05:00Z', deadlineOn: '2026-03-08' },
    { role: '研发,测试;\nEND:VEVENT\n' + '岗位'.repeat(50), notes: '私人笔记' })
  assert.equal(waitingDays(item, now), 1)
  assert.equal(waitingDays(application('applied'), now), null)
  assert.equal(waitingDays(application('offer', { appliedAt: at }), now), null)
  const file = calendarFile(applicationScheduleEvents([item]), now)
  assert.ok(file.split('\r\n').every(line => Buffer.byteLength(line) <= 75))
  assert.equal(file.match(/\r\nEND:VEVENT/g)?.length, 3)
  assert.ok(file.includes('DTSTART;VALUE=DATE:20260308')); assert.ok(file.includes('DTSTART:20260308T080500Z'))
  assert.ok(file.includes('研发\\,测试\\;\\nEND:VEVENT')); assert.ok(!file.includes('私人笔记'))
}))
