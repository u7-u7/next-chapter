<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { ArrowRight, CalendarDays, NotebookPen } from '@lucide/vue'
import type { Application } from '../../../shared/contracts'
import { applicationProgressLabels } from '../../../shared/application-tracker'
import { applicationScheduleEvents, localDayKey, isDeadlineSoon, needsFollowUp, nextFollowUp } from '../lib/applicationSchedule'

const props = defineProps<{ applications: Application[]; drafts: { id: string; title: string }[] }>()
const clock = ref(new Date())
let timer: ReturnType<typeof setInterval>
onMounted(()=>{ timer=setInterval(()=>{clock.value=new Date()},30000) })
onUnmounted(()=>clearInterval(timer))
const active = computed(()=>props.applications.filter(a=>a.status!=='closed'))
const today = computed(()=>applicationScheduleEvents(active.value).filter(e=>e.day===localDayKey(clock.value)&&['firstInterviewAt','secondInterviewAt','hrInterviewAt'].includes(e.kind)))
const deadline = computed(()=>active.value.filter(a=>isDeadlineSoon(a,clock.value)).sort((a,b)=>a.tracking.deadlineOn!.localeCompare(b.tracking.deadlineOn!)))
const waiting = computed(()=>active.value.filter(a=>a.tracking.progress==='awaiting_result'))
const due = computed(()=>active.value.filter(a=>needsFollowUp(a,clock.value)).sort((a,b)=>nextFollowUp(a,clock.value)!-nextFollowUp(b,clock.value)!))
const focus = ref<'interviews'|'deadline'|'waiting'|'due'>()
const groups = computed(()=>({
  interviews:{label:'今日面试',entries:today.value.map(e=>({item:e.application,label:e.label+' · '+new Date(e.at).toLocaleTimeString('zh-CN',{hour:'2-digit',minute:'2-digit'})}))},
  deadline:{label:'七天内截止',entries:deadline.value.map(item=>({item,label:item.tracking.deadlineOn+' 截止'}))},
  due:{label:'待跟进',entries:due.value.map(item=>({item,label:applicationProgressLabels[item.tracking.progress]}))},
  waiting:{label:'等待反馈',entries:waiting.value.map(item=>({item,label:'面试后等反馈'}))},
}))
const chosen=computed(()=>focus.value??(today.value.length?'interviews':due.value.length?'due':deadline.value.length?'deadline':'waiting'))
const entries=computed(()=>groups.value[chosen.value].entries)
</script>
<template>
  <section class="agenda">
    <header><h1>今天的安排</h1><RouterLink to="/applications?view=calendar"><CalendarDays :size="17"/>{{ clock.toLocaleDateString('zh-CN',{month:'long',day:'numeric',weekday:'short'}) }}</RouterLink></header>
    <div class="numbers">
      <button v-for="(group,key) in groups" :key="key" :aria-pressed="chosen===key" @click="focus=key">{{ group.label }}<strong>{{ group.entries.length }}</strong></button>
    </div>
    <RouterLink v-for="({item,label},i) in entries.slice(0,5)" :key="item.id+i" class="agenda-item" :to="{path:'/applications',query:{view:'progress',application:item.id}}">
      <span>{{ item.company }} · {{ item.role }}</span><small>{{ label }}</small><ArrowRight :size="16"/>
    </RouterLink>
    <p v-if="!entries.length" class="fine-print">暂无{{ groups[chosen].label }}的记录。<RouterLink to="/applications">打开求职管理表 →</RouterLink></p>
    <RouterLink v-if="entries.length>5" to="/applications?view=progress">打开管理表查看全部 →</RouterLink>
    <div class="quick"><RouterLink to="/materials">对照岗位准备</RouterLink><RouterLink to="/jobs?new=1">添加岗位</RouterLink><RouterLink to="/resumes?upload=1">导入简历</RouterLink><RouterLink to="/opportunities">找新机会</RouterLink></div>
  </section>
  <section v-if="drafts.length" class="drafts">
    <h2>继续编辑</h2>
    <RouterLink v-for="draft in drafts" :key="draft.id" :to="{path:'/templates',query:{draft:draft.id}}"><NotebookPen :size="16"/>{{ draft.title }}</RouterLink>
  </section>
</template>
<style scoped>
.agenda,.drafts{margin:18px 0 30px}.agenda header,.agenda-item,.drafts,.quick{display:flex;gap:14px;align-items:center;flex-wrap:wrap}.agenda header{justify-content:space-between;margin-bottom:20px}.agenda h1{font-size:var(--text-page)}.agenda header a,.drafts a{display:inline-flex;align-items:center;gap:8px}
.numbers{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:12px;margin-bottom:18px}.numbers button{padding:16px 20px;text-align:left;background:var(--surface);color:var(--muted);border:1px solid var(--line);border-radius:14px}.numbers strong{display:block;font:500 2rem var(--serif);color:var(--ink);margin-top:8px}.numbers [aria-pressed=true]{border-color:var(--primary);background:#f6ece3;color:var(--primary)}
.agenda-item{border-bottom:1px solid var(--line);padding:15px 4px;color:var(--ink)}.agenda-item span{flex:1;overflow-wrap:anywhere}.agenda-item small{color:var(--primary);font-size:var(--text-secondary)}.quick,.drafts{margin-top:22px}.quick a,.drafts a{padding:6px 12px;background:var(--soft);border-radius:7px;overflow-wrap:anywhere}.drafts h2{font-size:var(--text-title-sm)}
@media(max-width:650px){.numbers{grid-template-columns:1fr 1fr}.numbers button{padding:12px}.agenda-item small{max-width:44%}.quick,.drafts{gap:8px}}
</style>
