<script setup lang="ts">
import {jsonSnapshot} from '../../views/career/state'
import { computed, onBeforeUnmount, onMounted, reactive, watch } from 'vue'
import type { CareerScopeGuard } from '../../views/career/scope'
import type { CareerGenerationRun } from '../../types/careerGeneration'
import { createGenerationDisclosure, initialDisclosureState, type GenerationDisclosureClient } from './generationDisclosure'
const props = defineProps<{ scopeKey: string; sourceKey: string; compositionId: string; revision: number; modelId: string; parentRunId?: string; scope: CareerScopeGuard; client: GenerationDisclosureClient; disabled?: boolean }>()
const emit = defineEmits<{ submitted: [run: CareerGenerationRun]; blocking: [value: boolean];recovery:[import('./generationDisclosure').LegacyGenerationRecovery|null] }>()
const state = reactive(initialDisclosureState())
let control = createGenerationDisclosure(state, props.client, props.scope)
watch(() => [props.scopeKey, props.sourceKey, props.compositionId, props.revision, props.modelId, props.parentRunId, props.scope, props.client], () => {
  control.invalidate()
  control = createGenerationDisclosure(state, props.client, props.scope)
}, { flush: 'sync' })
watch(() => props.disabled, value => { if (value&&!['sending','uncertain','submitted'].includes(state.phase)) control.invalidate() }, { flush: 'sync' })
watch(()=>state.opaque,v=>emit('recovery',v?{...v}:null),{deep:true,flush:'sync'})
watch(() => state.phase, phase => emit('blocking', phase === 'sending' || phase === 'uncertain'), { flush: 'sync' })
let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => { timer = setInterval(() => control.tick(), 500) })
onBeforeUnmount(() => { if (timer) clearInterval(timer); control.invalidate() })
const pending = computed(() => state.phase === 'loading' || state.phase === 'sending')
const canLoad = computed(() => !props.disabled && !!props.compositionId && !!props.modelId && props.revision >= 2 && !state.opaque && !['loading', 'sending', 'uncertain', 'submitted'].includes(state.phase))
const selectedJSON = computed(() => state.intent ? JSON.stringify(state.intent.exact_payload, null, 2) : '')
async function load() { if (canLoad.value) await control.load(props.compositionId, props.revision, props.modelId, props.parentRunId) }
function approve(event: Event) { if (!props.disabled) control.approve((event.target as HTMLInputElement).checked) }
async function send(recovery = false) {
  if (props.disabled&&!recovery) return
  if (recovery) await control.recover(); else await control.submit()
  if (state.phase === 'submitted' && state.run) emit('submitted', jsonSnapshot(state.run))
}
</script>
<template>
  <section class="generation-disclosure" aria-labelledby="generation-disclosure-title">
    <h3 id="generation-disclosure-title">AI 编排发送预览</h3>
    <p>核对完整经历块不等于同意发送。先获取服务端预览，再单独决定是否发送。</p>
    <button type="button" :disabled="!canLoad" @click="load">获取发送预览（不会调用模型）</button>
    <p v-if="state.phase === 'loading'" role="status">正在读取本次发送意向…</p>
    <p v-if="state.message" role="status">{{ state.message }}</p>
    <article v-if="state.intent">
      <dl><dt>服务商</dt><dd>{{ state.intent.provider }}</dd><dt>模型</dt><dd>{{ state.intent.model_name }}（{{ state.intent.model_id }}）</dd><dt>接收地址</dt><dd>{{ state.intent.destination }}</dd><dt>有效期至</dt><dd>{{ state.intent.expires_at }}</dd></dl>
      <p>以下是将传给该模型服务商的全部选中数据，不含固定的系统约束和输出格式提示词。内容可能包含个人资料，不是自动脱敏结果；服务商可能执行请求并产生费用。</p>
      <p v-if="state.intent.prior_delivery_may_have_occurred" role="alert">上一次请求可能已被服务商执行或收费，但结果无法确认。本次是新的发送意向，再次确认可能产生新的费用。</p>
      <h4>确切选中数据</h4><pre>{{ selectedJSON }}</pre>
      <label><input type="checkbox" :checked="state.approved" :disabled="disabled || state.phase !== 'ready' || state.intent.consumed" @change="approve">我已核对以上资料、服务商与接收地址，同意本次发送。</label>
      <button type="button" :disabled="disabled || state.phase !== 'ready' || !state.approved || state.intent.consumed" @click="send()">确认本次发送</button>
      <button type="button" :disabled="disabled || pending || state.phase === 'uncertain'" @click="control.dismiss()">关闭预览，不发送</button>
      <p v-if="state.phase === 'sending'" role="status">正在提交本次同意。请勿重复操作；关闭页面不能保证撤销已提交请求。</p>
      <template v-if="state.phase === 'uncertain'"><p>不会自动重试或更换发送意向。可用原意向和同一请求编号尝试核对结果；若来源、边界或模型配置已变化，原请求核对也可能失败。可从生成运行历史查看已存在的任务，不要换新请求编号绕过限制；核对不创建新的一次发送。</p><button type="button" :disabled="!scope.ensureCurrent()" @click="send(true)">用原请求核对提交结果</button></template>
    </article>
    <article v-if="state.opaque"><p>私人正文已清除；原意向 {{ state.opaque.intent_id }} 的恢复标识和原键仍只保留本页。请在已有运行历史只读核对，不重建旧请求、不跨模式重新提交。</p><button type="button" @click="control.dismiss()">明确结束本地旧请求核对（不撤回服务器操作）</button></article>
    <article v-if="state.run"><p>本次任务：{{ state.run.id }} · 状态：{{ state.run.status }}</p>
      <p v-if="state.run.status === 'queued'">已记录本次同意，等待处理；不代表模型已执行或建议已生成。</p>
      <p v-if="state.run.delivery_may_have_occurred || state.run.status === 'unknown'">资料可能已送达服务商。取消只能停止本地后续处理，不能撤回对方已经接收的内容或保证退费。</p>
      <p>新一次发送必须重新获取并核对新的意向，不会自动再次调用模型。</p>
    </article>
  </section>
</template>
<style scoped>
.generation-disclosure { display: grid; gap: 1rem; min-width: 0; }
article { border: 1px solid var(--td-component-border); padding: 1rem; border-radius: var(--td-radius-default); }
dl { display: grid; grid-template-columns: auto 1fr; gap: .5rem 1rem; }
dd { margin: 0; overflow-wrap: anywhere; }
pre { white-space: pre-wrap; overflow-wrap: anywhere; font: inherit; max-height: 24rem; overflow: auto; }
label { display: block; margin-block: 1rem; }
button { margin-inline-end: .5rem; }
</style>
