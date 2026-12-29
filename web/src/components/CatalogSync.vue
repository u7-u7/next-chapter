<script setup lang="ts">
import { computed, ref } from 'vue'
import { Copy, LoaderCircle } from '@lucide/vue'
import type { OpportunityOverview } from '../../../shared/opportunities'

const props = defineProps<{ overview: OpportunityOverview; loading: boolean }>()
const emit = defineEmits<{ refresh: []; sources: [] }>()
const feedback = ref('')
const syncing = computed(() => props.overview.sources.some(source => source.status === 'syncing'))
const failed = computed(() => props.overview.sources.find(source => source.status === 'failed' || source.status === 'partial'))
const unconfirmed = computed(() => props.overview.total > 0 && props.overview.active === 0)
const stale = computed(() => props.overview.sources.filter(source => source.status === 'ready' &&
  source.total > 0 && source.active === 0 && Date.parse(source.snapshotAt || source.lastSuccessAt || '') < Date.now() - 7 * 86400000))
const heading = computed(() => syncing.value ? '岗位来源同步中' : failed.value ? failed.value.status === 'failed' ? '来源同步失败' : '来源同步不完整'
  : unconfirmed.value ? '当前没有确认在招的岗位'
  : stale.value.length ? `有 ${stale.value.length} 个来源超过 7 天未更新`
  : props.overview.sources.some(source => source.lastSuccessAt) ? '来源没有可显示的国内岗位' : '还没同步公开岗位')
const command = computed(() => {
  if (!failed.value && unconfirmed.value) return 'python3 scripts/local.py jobs --all'
  const sources = failed.value ? [failed.value] : stale.value
  const ids = sources.map(item => item.id).filter(id => /^[a-z][a-z0-9-]*$/.test(id))
  return 'python3 scripts/local.py jobs --source ' + (ids.join(' --source ') || 'stapply-jd')
})
async function copy() {
  try { await navigator.clipboard.writeText(command.value); feedback.value = '已复制同步命令。' }
  catch { feedback.value = '请选中上方命令手动复制。' }
}
</script>

<template>
  <section v-if="!overview.total || syncing || failed || unconfirmed || stale.length" class="sync" aria-label="岗位同步状态">
    <strong role="status"><LoaderCircle v-if="syncing" class="spin" :size="16"/>{{ heading }}</strong>
    <p v-if="syncing">同步期间会自动检查进度。已收录的岗位仍可查看。</p>
    <p v-else-if="failed">{{ failed.name }} · {{ failed.error || '本次同步未完成，请稍后重试。' }}</p>
    <p v-else-if="unconfirmed">已收录的岗位仍可查看。来源快照超过 7 天或岗位已下架时，系统会取消在招标记。请核对原招聘页，或联系管理员更新目录。</p>
    <p v-else-if="stale.length">{{ stale.map(item => item.name).join('、') }} 的岗位已转为待核实，其他来源仍可正常浏览。请核对原招聘页。</p>
    <p v-else>使用本地部署时，在项目目录运行下方命令即可导入京东岗位。使用共享站点时，请联系管理员同步。</p>
    <details v-if="!syncing" :open="!overview.total">
      <summary>{{ failed ? '重试同步' : unconfirmed ? '更新全部来源（下载量较大）' : stale.length ? '只更新过期来源' : '首次同步命令' }}</summary>
      <div class="command"><code>{{ command }}</code><button class="text-button" @click="copy"><Copy :size="14"/>复制命令</button></div>
      <p v-if="!failed">每天更新京东、拳头游戏、多邻国和 H&amp;M，可运行 <code>python3 scripts/local.py up --daily-jobs</code>。全部来源可选 <code>--daily-jobs-all</code>，每天下载量较大。使用 <code>--no-daily-jobs</code> 可关闭。</p>
      <p v-if="feedback" role="status">{{ feedback }}</p>
    </details>
    <div class="links">
      <button class="text-button" :disabled="loading" @click="emit('refresh')">查看进度</button>
      <button v-if="overview.sources.length" class="text-button" @click="emit('sources')">查看各来源状态</button>
      <RouterLink to="/jobs?new=1">直接粘贴目标岗位 →</RouterLink>
    </div>
  </section>
</template>

<style scoped>
.sync { padding: 1rem 1.25rem; margin-bottom: 1rem; border: 1px solid var(--line); background: var(--surface); border-radius: 12px; font-size: var(--text-secondary); }
strong, .links, .command, .command button { display: flex; align-items: center; flex-wrap: wrap; gap: .35rem .8rem; }
strong { font-size: var(--text-body); }
p { line-height: 1.6; color: var(--muted); margin: .5rem 0; }
summary { color: var(--primary); cursor: pointer; padding: .4rem 0; }
.command { padding: .5rem .75rem; border-radius: 8px; background: var(--canvas); }
code { user-select: all; overflow-wrap: anywhere; }
.links { margin-top: .5rem; }
.links a { color: var(--primary); }
.links button, .command button { min-height: 38px; }
</style>
