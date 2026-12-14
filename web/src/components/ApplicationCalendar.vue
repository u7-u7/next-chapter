<script setup lang="ts">
import CalendarSubscription from './CalendarSubscription.vue'
import { computed, nextTick, onMounted, onUnmounted, ref } from 'vue'
import { CalendarDays, ChevronLeft, ChevronRight, Clock3 } from '@lucide/vue'
import type { Application } from '../../../shared/contracts'
import { calendarFile, applicationMonthDays, applicationScheduleEvents, localDayDate, localDayKey, type ApplicationCalendarEvent } from '../lib/applicationSchedule'

const props = defineProps<{ applications: Application[] }>()
const emit = defineEmits<{ open: [application: Application] }>()
const clock = ref(new Date()), month = ref(new Date(clock.value.getFullYear(), clock.value.getMonth(), 1)), selectedDay = ref(localDayKey(clock.value))
const agenda = ref<HTMLElement | null>(null)
const weekdayNames = ['周一', '周二', '周三', '周四', '周五', '周六', '周日']
const events = computed(() => applicationScheduleEvents(props.applications))
const monthKey = computed(() => `${String(month.value.getFullYear()).padStart(4, '0')}-${String(month.value.getMonth() + 1).padStart(2, '0')}`)
const monthEvents = computed(() => events.value.filter(event => event.day.startsWith(`${monthKey.value}-`)))
const byDay = computed(() => {
  const grouped = new Map<string, ApplicationCalendarEvent[]>()
  for (const event of events.value) {
    const dayEvents = grouped.get(event.day) ?? []; dayEvents.push(event); grouped.set(event.day, dayEvents)
  }
  return grouped
})
const weeks = computed(() => {
  const days = applicationMonthDays(month.value)
  return Array.from({ length: 6 }, (_, index) => days.slice(index * 7, index * 7 + 7))
})
const monthDays = computed(() => [...byDay.value.entries()].filter(([day]) => day.startsWith(`${monthKey.value}-`)).map(([day, items]) => ({ day, events: items })))
const selectedEvents = computed(() => byDay.value.get(selectedDay.value) ?? [])
const todayKey = computed(() => localDayKey(clock.value))
const monthTitle = computed(() => new Intl.DateTimeFormat('zh-CN', { year: 'numeric', month: 'long' }).format(month.value))
let ticker: ReturnType<typeof setInterval> | undefined

function exportMonth() {
  const data = new Blob([calendarFile(monthEvents.value)], { type: 'text/calendar;charset=utf-8' })
  const anchor = document.createElement('a'), url = URL.createObjectURL(data)
  anchor.href = url; anchor.download = '求职日程-' + monthKey.value + '.ics'; anchor.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
function dayTitle(key: string) {
  const date = localDayDate(key)
  return date ? new Intl.DateTimeFormat('zh-CN', { year: 'numeric', month: 'long', day: 'numeric', weekday: 'long' }).format(date) : key
}
function eventTime(event: ApplicationCalendarEvent) {
  if (event.allDay) return '全天'
  return new Intl.DateTimeFormat('zh-CN', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).format(event.at)
}
function eventLabel(event: ApplicationCalendarEvent) { return `${dayTitle(event.day)} ${eventTime(event)} ${event.label}：${event.application.company} · ${event.application.role}` }
function moveMonth(offset: number) {
  const date = new Date(month.value); date.setMonth(date.getMonth() + offset); date.setDate(1)
  month.value = date; selectedDay.value = localDayKey(date)
}
function today() { clock.value = new Date(); month.value = new Date(clock.value.getFullYear(), clock.value.getMonth(), 1); selectedDay.value = todayKey.value }
function selectDay(key: string) { selectedDay.value = key; void nextTick(() => agenda.value?.focus()) }
onMounted(() => { ticker = setInterval(() => { clock.value = new Date() }, 60000) })
onUnmounted(() => { if (ticker) clearInterval(ticker) })
</script>

<template>
  <section class="application-calendar" aria-label="个人求职日历">
    <header class="calendar-header"><div><h2>{{ monthTitle }}</h2><p>本月 {{ monthEvents.length }} 项安排 · 本地时间</p></div><div class="calendar-navigation"><button type="button" class="icon-button" aria-label="上一月" @click="moveMonth(-1)"><ChevronLeft :size="19"/></button><button type="button" class="button secondary small" aria-label="回到今天" @click="today">今天</button><button type="button" class="icon-button" aria-label="下一月" @click="moveMonth(1)"><ChevronRight :size="19"/></button></div></header>
    <button v-if="monthEvents.length" type="button" class="text-button" @click="exportMonth">导出本月 {{ monthEvents.length }} 项日程（.ics）</button>
    <CalendarSubscription/>
    <p v-if="!events.length" class="notice calendar-no-dates">{{ applications.length ? '当前记录还没有填写日期。在记录里补上投递、面试或下一步时间，就会出现在这里。' : '还没有求职记录。添加一条公司和岗位，再填写想跟进的日期。' }}</p>
    <div class="calendar-desktop" data-calendar-desktop>
      <table class="calendar-month" aria-label="求职月历"><thead><tr><th v-for="day in weekdayNames" :key="day" scope="col">{{ day }}</th></tr></thead><tbody><tr v-for="(week, weekIndex) in weeks" :key="weekIndex"><td v-for="day in week" :key="day.key" :class="{ outside: !day.inMonth, selected: selectedDay === day.key, today: todayKey === day.key }"><button type="button" class="calendar-date" :data-calendar-day="day.key" :aria-label="`${dayTitle(day.key)}，${byDay.get(day.key)?.length || 0} 项安排`" :aria-pressed="selectedDay === day.key" @click="selectDay(day.key)">{{ day.date.getDate() }}<span v-if="day.key === todayKey">今天</span></button><div class="calendar-cell-events"><button v-for="event in (byDay.get(day.key) || []).slice(0, 3)" :key="event.id" type="button" class="calendar-event" :class="event.kind" :data-calendar-event="event.id" :aria-label="eventLabel(event)" :title="eventLabel(event)" @click="emit('open', event.application)"><span class="calendar-event-kind">{{ event.label }} · {{ eventTime(event) }}</span><span class="calendar-event-title">{{ event.application.company }} · {{ event.application.role }}</span></button><button v-if="(byDay.get(day.key)?.length || 0) > 3" type="button" class="calendar-more" :aria-label="`查看${dayTitle(day.key)}全部${byDay.get(day.key)?.length}项安排`" @click="selectDay(day.key)">还有 {{ (byDay.get(day.key)?.length || 0) - 3 }} 项 · 查看全部</button></div></td></tr></tbody></table>
      <section ref="agenda" class="calendar-day-agenda" tabindex="-1" :aria-label="`${dayTitle(selectedDay)}安排`"><header><h3>{{ dayTitle(selectedDay) }}<span v-if="selectedDay === todayKey">今天</span></h3><span>{{ selectedEvents.length }} 项安排</span></header><div v-if="selectedEvents.length" class="calendar-agenda-events"><button v-for="event in selectedEvents" :key="event.id" type="button" class="calendar-agenda-event" :data-calendar-event="event.id" @click="emit('open', event.application)"><span class="calendar-time"><Clock3 :size="13"/>{{ eventTime(event) }}</span><span class="calendar-label" :class="event.kind">{{ event.label }}</span><span class="calendar-agenda-company">{{ event.application.company }}<small>{{ event.application.role }}</small></span></button></div><p v-else class="calendar-empty-day">这一天没有填写安排。选择其他日期，或在投递记录中补充时间。</p></section>
    </div>
    <section class="calendar-mobile" data-calendar-mobile aria-label="本月手机日程"><article v-for="day in monthDays" :key="day.day" class="calendar-mobile-day" :class="{ today: day.day === todayKey }"><header><h3>{{ dayTitle(day.day) }}</h3><span v-if="day.day === todayKey">今天</span><span v-else>{{ day.events.length }} 项</span></header><button v-for="event in day.events" :key="event.id" type="button" class="calendar-mobile-event" :data-calendar-event="event.id" :aria-label="eventLabel(event)" @click="emit('open', event.application)"><div><span class="calendar-label" :class="event.kind">{{ event.label }}</span><span class="calendar-time">{{ eventTime(event) }}</span></div><strong>{{ event.application.company }}</strong><span class="calendar-mobile-role">{{ event.application.role }}</span></button></article><div v-if="!monthDays.length" class="calendar-month-empty"><CalendarDays :size="34" :stroke-width="1.3"/><h3>这个月还没有填写安排</h3><p>试试切换月份，或在投递记录里补上日期。没有日期的记录仍保留在管理表中。</p></div></section>
  </section>
</template>

<style scoped>
.application-calendar{min-width:0}.calendar-header{display:flex;justify-content:space-between;align-items:center;gap:20px;padding:23px 25px 18px;background:var(--surface);border:1px solid var(--line);border-radius:12px 12px 0 0}.calendar-header .eyebrow{margin:0 0 7px}.calendar-header h2{font-family:var(--serif);font-size:var(--text-title,1.45rem);font-weight:400;margin:0 0 6px}.calendar-header p:last-child{font-size:var(--text-secondary,.875rem);color:var(--muted);margin:0}.calendar-navigation{display:flex;align-items:center;gap:7px;flex-shrink:0}.calendar-no-dates{border-radius:0;margin:0}.calendar-month{width:100%;table-layout:fixed;border-collapse:separate;border-spacing:0;border:1px solid var(--line);background:var(--surface);font-size:var(--text-secondary,.875rem);border-radius:0 0 10px 10px;overflow:hidden}.calendar-month th{width:14.2857%;padding:12px 6px;text-align:center;font-size:var(--text-secondary,.875rem);background:var(--soft);border-bottom:1px solid var(--line);color:var(--muted)}.calendar-month td{width:14.2857%;padding:8px 6px 10px;height:10.4rem;border-bottom:1px solid var(--line);border-right:1px solid var(--line);vertical-align:top}.calendar-month tr:last-child td{border-bottom:0}.calendar-month td:last-child{border-right:0}.calendar-month .outside{background:color-mix(in srgb,var(--soft) 50%,var(--surface))}.calendar-month .outside .calendar-date{color:var(--muted)}.calendar-month .selected{background:#cc785c0a}.calendar-date{display:flex;gap:4px;align-items:center;justify-content:center;min-width:2rem;min-height:2rem;padding:4px 6px;margin-bottom:6px;border:0;border-radius:6px;background:transparent;font-size:var(--text-secondary,.875rem)}.calendar-date>span{font-size:var(--text-secondary,.875rem)}.calendar-month .today .calendar-date{background:var(--primary);color:#fff}.calendar-cell-events{display:grid;gap:5px}.calendar-event{display:block;width:100%;min-width:0;overflow:hidden;text-align:left;padding:6px;border:1px solid var(--line);border-left:3px solid #a99c88;border-radius:5px;background:var(--surface);color:var(--body)}.calendar-event-kind,.calendar-event-title{display:block;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:var(--text-secondary,.875rem);line-height:1.6}.calendar-event-kind{color:var(--muted)}.calendar-event-title{color:var(--ink);font-size:var(--text-body,1rem)}.calendar-event.assessmentAt,.calendar-event.writtenAt{border-left-color:#6b89a3}.calendar-event.firstInterviewAt,.calendar-event.secondInterviewAt,.calendar-event.hrInterviewAt{border-left-color:var(--accent)}.calendar-event.deadlineOn{border-left-color:var(--danger)}.calendar-event.opensOn{border-left-color:var(--success)}.calendar-event.nextAt{border-left-color:#8174a0}.calendar-more{min-height:2.5rem;border:0;background:transparent;color:var(--primary);text-align:left;font-size:var(--text-secondary,.875rem);padding:5px 2px;line-height:1.6}.calendar-day-agenda{margin-top:20px;border:1px solid var(--line);border-radius:10px;background:var(--surface);padding:20px;outline-offset:4px}.calendar-day-agenda>header{display:flex;justify-content:space-between;gap:15px;align-items:baseline;margin-bottom:14px}.calendar-day-agenda h3{font-size:var(--text-body,1rem);font-weight:500;margin:0}.calendar-day-agenda h3>span{margin-left:9px;color:var(--primary);font-size:var(--text-secondary,.875rem)}.calendar-day-agenda>header>span{font-size:var(--text-secondary,.875rem);color:var(--muted)}.calendar-agenda-events{display:grid;gap:7px}.calendar-agenda-event{display:flex;align-items:center;gap:13px;width:100%;min-width:0;text-align:left;border:1px solid var(--line);border-radius:6px;background:var(--canvas);padding:11px 13px}.calendar-time{display:inline-flex;align-items:center;gap:5px;color:var(--muted);font-size:var(--text-secondary,.875rem);white-space:nowrap}.calendar-label{font-size:var(--text-secondary,.875rem);line-height:1.6;padding:3px 7px;border:1px solid var(--line);border-radius:5px;color:var(--muted);background:var(--soft);flex-shrink:0}.calendar-label.deadlineOn{color:var(--danger)}.calendar-label.opensOn{color:var(--success)}.calendar-agenda-company{font-size:var(--text-body,1rem);min-width:0;overflow-wrap:anywhere}.calendar-agenda-company>small{display:block;color:var(--muted);font-size:var(--text-secondary,.875rem);margin-top:3px}.calendar-empty-day{font-size:var(--text-secondary,.85rem);color:var(--muted);margin:0;line-height:1.9}.calendar-mobile{display:none}.calendar-month-empty{text-align:center;color:var(--muted);padding:38px 20px}.calendar-month-empty>svg{color:var(--accent);margin-bottom:14px}.calendar-month-empty h3{font-size:var(--text-title-sm,1rem);font-weight:400;color:var(--ink)}.calendar-month-empty p{font-size:var(--text-secondary,.85rem);line-height:1.9;margin-bottom:0}@media(max-width:760px){.calendar-desktop{display:none}.calendar-mobile{display:grid;gap:13px;border:1px solid var(--line);background:var(--surface);border-radius:0 0 10px 10px;padding:15px}.calendar-header{padding:18px;align-items:flex-start;gap:12px;flex-wrap:wrap}.calendar-header h2{font-size:var(--text-title-sm,1.1rem)}.calendar-header p:last-child{font-size:var(--text-secondary,.875rem)}.calendar-navigation{gap:3px;margin-left:auto}.calendar-mobile-day{border:1px solid var(--line);border-radius:8px;overflow:hidden;min-width:0}.calendar-mobile-day.today{border-color:var(--accent)}.calendar-mobile-day>header{display:flex;align-items:center;justify-content:space-between;gap:12px;background:var(--soft);padding:12px 13px}.calendar-mobile-day h3{font-size:var(--text-body,1rem);font-weight:500;line-height:1.7;margin:0}.calendar-mobile-day>header>span{font-size:var(--text-secondary,.875rem);color:var(--muted);flex-shrink:0}.calendar-mobile-day.today>header>span{color:var(--primary)}.calendar-mobile-event{display:flex;flex-direction:column;gap:7px;text-align:left;border:0;border-top:1px solid var(--line);border-radius:0;background:var(--surface);padding:13px;width:100%;min-width:0}.calendar-mobile-event>div{display:flex;align-items:center;justify-content:space-between;gap:10px}.calendar-mobile-event strong{font-size:var(--text-body,1rem);font-weight:500;line-height:1.8;overflow-wrap:anywhere}.calendar-mobile-role{font-size:var(--text-secondary,.85rem);line-height:1.8;color:var(--muted);overflow-wrap:anywhere}}@media(prefers-reduced-motion:reduce){.application-calendar *{scroll-behavior:auto}}
</style>
