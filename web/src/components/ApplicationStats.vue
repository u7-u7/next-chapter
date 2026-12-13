<script setup lang="ts">
import { computed } from 'vue'
import type { Application } from '../../../shared/contracts'
import { applicationProgressLabels, applicationProgressOrder } from '../../../shared/application-tracker'
import { waitingDays } from '../lib/applicationSchedule'

const props = defineProps<{ applications: Application[]; now: Date }>()
const emit = defineEmits<{ open: [application: Application] }>()
const stages = computed(() => applicationProgressOrder.map(progress => ({
  progress, count: props.applications.filter(item => item.tracking.progress === progress).length,
})).filter(item => item.count))
const waiting = computed(() => props.applications.map(item => ({ item, days: waitingDays(item, props.now) }))
  .filter(row => row.days !== null).sort((a, b) => Number(b.days) - Number(a.days)))
const reviews = computed(() => props.applications.filter(item => item.tracking.hasReview || item.tracking.interviewReview?.trim()).length)
const reasons = computed(() => {
  const counts = new Map<string, number>()
  for (const item of props.applications) {
    if (item.tracking.progress !== 'withdrawn') continue
    const reason = item.tracking.withdrawalReason || '未填写'
    counts.set(reason, (counts.get(reason) ?? 0) + 1)
  }
  return [...counts].sort((a, b) => b[1] - a[1])
})
</script>

<template>
  <details class="stats">
    <summary>阶段与复盘 · 当前筛选 {{ applications.length }} 条</summary>
    <div class="counts">
      <span v-for="row in stages" :key="row.progress">{{ applicationProgressLabels[row.progress] }} <strong>{{ row.count }}</strong></span>
    </div>
    <p>其中 {{ reviews }} 条写过真实面试复盘。模拟练习单独记录。</p>
    <template v-if="reasons.length">
      <h3>主动放弃原因</h3>
      <div class="counts"><span v-for="[reason, count] in reasons" :key="reason">{{ reason }} <strong>{{ count }}</strong></span></div>
    </template>
    <h3>等待反馈</h3>
    <p>按已记录的投递日或最近面试日计算，仅统计已投递、面试后等反馈两个阶段。</p>
    <div v-if="waiting.length" class="waiting">
      <button v-for="row in waiting" :key="row.item.id" class="text-button" @click="emit('open', row.item)">
        {{ row.item.company }} · {{ row.item.role }}
        <span>{{ row.item.tracking.progress === 'applied' ? '投递后' : '面试后' }} {{ row.days }} 天</span>
      </button>
    </div>
    <p v-else>暂无可计算等待天数的记录。</p>
  </details>
</template>

<style scoped>
.stats { margin: .5rem 0; padding-inline: .85rem; border-radius: 8px; background: var(--soft); font-size: var(--text-secondary); }
summary { padding-block: .75rem; cursor: pointer; color: var(--primary); }
.counts { display: flex; gap: .5rem 1.2rem; flex-wrap: wrap; overflow-wrap: anywhere; }
.counts strong { margin-left: .2rem; }
.waiting { max-height: 14rem; overflow: auto; }
.waiting button { display: flex; justify-content: space-between; width: 100%; gap: .75rem; text-align: left; overflow-wrap: anywhere; padding: .625rem 0; }
.waiting span { flex-shrink: 0; }
h3 { font-size: var(--text-body); margin: .7rem 0 .35rem; }
p { margin: .35rem 0; color: var(--muted); padding-bottom: .5rem; }
</style>
