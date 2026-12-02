<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { blockEligible, initialBlocks, mergeBlocks, previewBlocks, splitBlock, validPartition, type CompositionGroup, type ConfirmedBlock } from './compositionBlocks'
// sourceKey must pin BOTH resume and JD IDs/revisions/basis hashes; scopeKey identifies the active principal.
const props = defineProps<{ scopeKey: string; sourceKey: string; groups: readonly CompositionGroup[]; savedBlocks?: readonly ConfirmedBlock[]; disabled?: boolean }>()
const emit = defineEmits<{ change: [value: { blocks: ConfirmedBlock[]; dirty: boolean; valid: boolean }]; reset: [value: { reason: 'source-changed'; discardedDirty: boolean }] }>()
const blocks = ref<ConfirmedBlock[]>([])
const dirty = ref(false)
const discarded = ref(false)
const uid = () => crypto.randomUUID()
const valid = computed(() => !!props.scopeKey && !!props.sourceKey && validPartition(props.groups, blocks.value))
const preview = computed(() => valid.value ? previewBlocks(props.groups, blocks.value) : [])
function publish() { emit('change', { blocks: blocks.value.map(b => ({ ...b, GroupIDs: [...b.GroupIDs] })), dirty: dirty.value, valid: valid.value }) }
watch(() => [props.scopeKey, props.sourceKey, props.groups, props.savedBlocks] as const, (next, previous) => {
  const restore = !previous || (previous[0] === next[0] && previous[1] === next[1] && previous[2] === next[2] && previous[3] !== next[3])
  const wasDirty = dirty.value
  discarded.value = wasDirty; dirty.value = false
  blocks.value = props.scopeKey && props.sourceKey ? (restore && props.savedBlocks && validPartition(props.groups, props.savedBlocks) ? props.savedBlocks.map(b => ({ ...b, GroupIDs: [...b.GroupIDs] })) : initialBlocks(props.groups, uid)) : []
  emit('reset', { reason: 'source-changed', discardedDirty: wasDirty }); publish()
}, { immediate: true, deep: true, flush: 'sync' })
function replace(next: ConfirmedBlock[]) { if (props.disabled) return; blocks.value = next; dirty.value = true; publish() }
function confirm(index: number, event: Event) {
  const checked = (event.target as HTMLInputElement).checked
  replace(blocks.value.map((b, i) => i === index ? { ...b, Confirmed: checked, Movable: false } : b))
}
function movable(index: number, event: Event) {
  const checked = (event.target as HTMLInputElement).checked
  replace(blocks.value.map((b, i) => i === index ? { ...b, Movable: checked && b.Confirmed && blockEligible(props.groups, b) } : b))
}
function group(id: string) { return props.groups.find(g => g.id === id) }
</script>
<template>
  <section class="composition-blocks" aria-label="简历完整块边界确认">
    <h2>完整块边界确认</h2>
    <p>原分组不一定是一段完整经历。请将公司、职位、日期与成果条目作为整体核对，再确认边界。这里不会改写或发送任何原文。</p>
    <p>“未分类”不是自动脱敏；请检查姓名、联系方式等隐私。块确认和允许移动不代表同意传送给模型。</p>
    <p v-if="discarded" role="alert">来源或账户已变化，旧边界草稿与确认已丢弃。请重新核对。</p>
    <p v-if="!valid" role="alert">来源无效或分组不完整，无法确认或预览。</p>
    <fieldset :disabled="disabled"><article v-for="(block, index) in blocks" :key="block.ID">
      <h3>块 {{ index + 1 }}</h3>
      <div v-for="(groupID, position) in block.GroupIDs" :key="groupID">
        <p>原分组：{{ groupID }}</p>
        <div v-for="claim in group(groupID)?.claims" :key="claim.id">
          <p>{{ claim.kind }} / {{ claim.field }} · {{ claim.status }} · {{ claim.origin }}</p>
          <pre>{{ claim.value }}</pre>
          <details><summary>证据与原文定位</summary>
            <p v-if="!claim.evidence.length">无证据定位</p>
            <div v-for="(evidence, n) in claim.evidence" :key="n">
              <pre>{{ evidence.quote }}</pre><p>字符 {{ evidence.start }}–{{ evidence.end }} · {{ evidence.coverage }} · {{ evidence.quote_sha256 }}</p>
              <pre>{{ JSON.stringify(evidence.locators, null, 2) }}</pre>
            </div>
          </details>
        </div>
        <button v-if="position + 1 < block.GroupIDs.length" type="button" @click="replace(splitBlock(blocks, index, position + 1, uid))">在此分组后拆分</button>
      </div>
      <label><input type="checkbox" :checked="block.Confirmed" :disabled="!valid" @change="confirm(index, $event)">我已核对此块包含完整经历边界</label>
      <label><input type="checkbox" :checked="block.Movable" :disabled="!valid || !block.Confirmed || !blockEligible(groups, block)" @change="movable(index, $event)">允许整体移动此块</label>
      <p v-if="!blockEligible(groups, block)">此块含未确认或不支持的字段，保持锁定，不进入传送候选。</p>
      <button v-if="index + 1 < blocks.length" type="button" @click="replace(mergeBlocks(blocks, index, uid))">与下一块合并（重新确认）</button>
    </article>
    </fieldset><h3>本地传送候选预览（尚未传送）</h3>
    <p>锁定块不包含在此预览。真正发送需要独立授权与服务端校验。</p>
    <p v-if="!preview.length">没有允许移动的已确认块。</p>
    <article v-for="item in preview" :key="item.ID"><div v-for="g in item.groups" :key="g.id"><pre v-for="c in g.claims" :key="c.id">{{ c.value }}</pre></div></article>
  </section>
</template>
<style scoped>
.composition-blocks { display: grid; gap: 1rem; min-width: 0; }
article { border: 1px solid var(--td-component-border); padding: 1rem; border-radius: .5rem; }
label { display: block; margin-block: .75rem; }
pre { white-space: pre-wrap; overflow-wrap: anywhere; font: inherit; }
button { margin-block: .5rem; }
</style>
