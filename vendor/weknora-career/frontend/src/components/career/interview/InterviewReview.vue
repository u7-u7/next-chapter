<script setup lang="ts">
import { computed } from 'vue'
import type { InterviewMessage } from '../../../types/careerInterview'
import { validInterviewReview, rubricLabels, verifyAnswerReference } from './evidence'
import InterviewEvidence from './InterviewEvidence.vue'
const props = defineProps<{ review: unknown; transcript: readonly InterviewMessage[] }>()
const valid = computed(() => validInterviewReview(props.review) ? props.review : null)
const citationsVerified = computed(() => !!valid.value && valid.value.dimensions.every(dimension => dimension.evidence.every(reference => verifyAnswerReference(reference, props.transcript).status === 'verified')))
</script>
<template>
 <section class="career-card interview-review"><h3>模型主观复盘</h3><p class="career-notice">这不是技术正确率、资历核验或录用概率。引用逐字相等也不能证明评分推理成立；请结合真实回答自行核对。不计算总准确率。</p>
 <p v-if="!valid" role="alert">复盘结构或 rubric 不符合要求，暂不展示评分。</p>
 <p v-else-if="!citationsVerified" role="alert">当前回答原文无法完整核对复盘引用，暂不展示评分。请重新读取有权访问的会话；不将未核对引用当作有效证据。</p>
 <template v-else><p>量表 {{ valid.rubric_version }} · 模型主观判断</p><p>0 未在引用回答中体现 · 1 有限 · 2 部分 · 3 清晰 · 4 在这次回答中充分；不是客观能力评级。</p>
 <article v-for="dimension in valid.dimensions" :key="dimension.id"><h4>{{ rubricLabels[dimension.id] }}：{{ dimension.status === 'insufficient_evidence' ? '证据不足（不评分）' : `${dimension.score} / 4` }}</h4><p class="review-text">{{ dimension.assessment }}</p><p class="review-text">改进建议（模型意见）：{{ dimension.improvement }}</p><InterviewEvidence v-for="(reference,index) in dimension.evidence" :key="`${reference.answer_id}-${index}`" :reference="reference" :transcript="transcript"/></article></template>
 </section>
</template>
<style scoped>.review-text { white-space:pre-wrap; overflow-wrap:anywhere; } article { border-top:1px solid var(--c-line); padding:var(--app-space-3) 0; }</style>
