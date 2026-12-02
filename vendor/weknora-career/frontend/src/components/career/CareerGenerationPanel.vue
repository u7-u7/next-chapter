<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { careerGenerationDisclosureClient, getCareerGenerationCapabilities } from '../../api/careerGeneration'
import type { CareerGenerationCapabilities } from '../../types/careerGeneration'
import type { CareerScopeGuard } from '../../views/career/scope'
import { usableGenerationCapabilities } from './generationCapabilities'
import CareerGenerationDisclosure from './CareerGenerationDisclosure.vue'
import CareerModelPreference from './CareerModelPreference.vue'
const props = defineProps<{ scope: CareerScopeGuard; scopeKey: string; sourceKey: string; compositionId: string; revision: number; disabled: boolean }>()
const emit = defineEmits<{ blocking: [value: boolean]; runKnown: [id: string];recovery:[import('./generationDisclosure').LegacyGenerationRecovery|null] }>()
const capabilities = ref<CareerGenerationCapabilities | null>(null), modelId = ref(''), loading = ref(false), blocking = ref(false)
const preferencesBlocked=ref(false)
let epoch = 0, request: AbortController | undefined
const client = computed(() => careerGenerationDisclosureClient(props.scope))
const available = computed(() => usableGenerationCapabilities(capabilities.value))
const selected = computed(() => available.value && capabilities.value?.models.some(m => m.id === modelId.value))
function clear() { epoch++; request?.abort(); capabilities.value = null; modelId.value = ''; loading.value = false; blocking.value = false; emit('blocking', false) }
function block(value: boolean) { blocking.value = value; emit('blocking', value) }
async function refresh() {
  if (blocking.value || loading.value || !props.scope.ensureCurrent()) return
  clear(); const cycle = epoch; request = new window.AbortController(); loading.value = true
  try {
    const response = await getCareerGenerationCapabilities(props.scope, request.signal)
    if (cycle === epoch && props.scope.ensureCurrent() && response.success && usableGenerationCapabilities(response.data)) capabilities.value = response.data
  } catch { /* Unavailable remains closed; never display provider errors or secrets. */ }
  finally { if (cycle === epoch) loading.value = false }
}
watch(() => [props.scopeKey, props.scope], clear, { flush: 'sync' })
watch(() => props.sourceKey, () => { modelId.value = '' }, { flush: 'sync' })
onMounted(() => { void refresh() }); onBeforeUnmount(clear)
</script>
<template>
  <section aria-labelledby="generation-panel-title">
    <h3 id="generation-panel-title">AI 编排（独立发送授权）</h3>
    <CareerModelPreference :scope="scope" :model-ids="capabilities?.models.map(m=>m.id)||[]" :disabled="disabled||blocking" @choose="modelId=$event" @blocked="preferencesBlocked=$event" />
    <p>先保存人工边界，再选择当前服务端允许的模型。没有模型能力时不能发送；能力可用也不代表生成结果已经验收。</p>
    <button type="button" :disabled="loading || blocking" @click="refresh">刷新服务端生成能力</button>
    <p v-if="loading" role="status">读取生成能力中…</p>
    <p v-else-if="!available" role="status">当前服务端未提供可用的私有生成能力或读取失败，发送已禁用。来源整理与边界保存仍可使用。</p>
    <label v-if="available">选择模型（不自动选择）<select v-model="modelId" :disabled="disabled || blocking"><option value="">请选择模型</option><option v-for="model in capabilities?.models" :key="model.id" :value="model.id">{{ model.provider }} / {{ model.model_name }} · {{ model.destination }}</option></select></label>
    <p v-if="disabled">请使用最新草稿、保存边界，并处理未保存更改后再预览；历史修订不能发送。</p>
    <CareerGenerationDisclosure :scope="scope" :scope-key="scopeKey" :source-key="sourceKey" :composition-id="compositionId" :revision="revision" :model-id="modelId" :client="client" :disabled="disabled || loading || !selected || preferencesBlocked" @blocking="block" @recovery="emit('recovery',$event)" @submitted="emit('runKnown', $event.id)" />
  </section>
</template>
