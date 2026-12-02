<script setup lang="ts">
import { computed } from 'vue'
import type { InterviewMessage } from '../../../types/careerInterview'
import { verifySourceReference, verifyAnswerReference, type SourceReference, type AnswerReference, type InterviewSource } from './evidence'
const props = defineProps<{ reference: SourceReference | AnswerReference; sources?: readonly InterviewSource[]; transcript?: readonly InterviewMessage[] }>()
const result = computed(() => 'source_id' in props.reference ? verifySourceReference(props.reference, props.sources ?? []) : verifyAnswerReference(props.reference, props.transcript ?? []))
const identifier = computed(() => 'source_id' in props.reference ? props.reference.source_id : props.reference.answer_id)
</script>
<template>
 <article class="interview-evidence"><p>引用 {{ identifier }} · 字符区间 [{{ reference.start }}, {{ reference.end }})（Unicode codepoint）</p>
 <template v-if="result.status === 'verified'"><p class="evidence-context">{{ result.before }}<mark>{{ result.quote }}</mark>{{ result.after }}</p><small>已核对逐字引用，展示前后最多 80 字符；仅证明文本存在，不证明评价或推理正确。</small></template>
 <p v-else role="status">{{ result.reason }}。不显示已验证高亮。</p>
 </article>
</template>
<style scoped>
.interview-evidence { border:1px solid var(--c-line); border-radius:var(--app-radius-sm); padding:var(--app-space-3); margin:var(--app-space-2) 0; } .evidence-context { white-space:pre-wrap; overflow-wrap:anywhere; } mark { background:var(--c-brand-soft); color:var(--c-text); } small { color:var(--c-muted); }
</style>
