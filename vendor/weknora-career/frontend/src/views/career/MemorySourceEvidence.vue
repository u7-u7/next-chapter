<script setup lang="ts">
import {ref,watch,onUnmounted} from 'vue'
import {getCareerMatch} from '@/api/career'
import {careerInterviewGenerationClient} from '@/api/careerInterviewGeneration'
import {careerRoadmapClient} from '@/api/careerRoadmap'
import type {MemorySource} from '@/types/careerMemory'
import type {CareerScopeGuard} from './scope'
import {latestRead,requireSuccess} from './state'
import {memoryError,memoryStatus} from './memory'
const props=defineProps<{scope:CareerScopeGuard;source:MemorySource;disabled:boolean}>(),emit=defineEmits<{privateGone:[]}>()
const text=ref(''),loading=ref(false),error=ref(''),read=latestRead()
function clear(){read.cancel();text.value='';error.value='';loading.value=false}
watch(()=>JSON.stringify(props.source),clear)
onUnmounted(clear)
async function load(){if(props.disabled||!props.scope.ensureCurrent())return;const t=read.start(),source=props.source;text.value='';error.value='';loading.value=true;try{let value='';if(source.kind==='match_requirement'){const r=requireSuccess(await getCareerMatch(props.scope,source.report_id,source.revision,t.signal)).data;const a=r.assessments.find(a=>a.requirement_id===source.requirement_id);if(r.id!==source.report_id||r.revision!==source.revision||!a)throw new Error('Source binding mismatch');value=`固定匹配修订 ${r.revision}；人工审阅状态 ${a.status}；说明：${a.reason}。缺少证据不是已证明的技能差距。`}else if(source.kind==='interview_review_dimension'){const r=await careerInterviewGenerationClient(props.scope).output(source.run_id,t.signal);const d=r.review?.dimensions.find(d=>d.id===source.dimension_id);if(r.run_id!==source.run_id||r.review?.assessment_kind!=='model_subjective'||!d)throw new Error('Source binding mismatch');value=`模型主观复盘：${d.assessment}；改进建议：${d.improvement}。${d.status==='insufficient_evidence'?'证据不足，不代表能力差。':'这里不展示未经实际回答引用核对的分数。'}`}else{const r=requireSuccess(await careerRoadmapClient(props.scope).get(source.roadmap_id,source.revision,t.signal)).data;const entry=r.checkins.find(c=>c.id===source.checkin_id);if(r.id!==source.roadmap_id||r.revision!==source.revision||!entry)throw new Error('Source binding mismatch');value=`历史自报修订 ${r.revision}；日期 ${entry.reported_date}；${entry.kind==='complete'?'自报完成':'自报进度'}：${entry.note}。${r.revocations.some(v=>v.checkin_id===entry.id)?'该快照已有撤销。':''}当前撤销情况以记忆的实时来源状态为准。`}if(t.isCurrent())text.value=value}catch(e){if(t.isCurrent()){error.value=memoryError(e);if([401,403,404].includes(memoryStatus(e))){clear();emit('privateGone')}}}finally{if(t.isCurrent())loading.value=false}}
</script>
<template><div><button :disabled="disabled||loading" @click="load">只读追溯这条固定来源</button><p v-if="loading">读取来源中…</p><p v-if="text">{{ text }}</p><p v-if="error" role="alert">{{ error }}</p></div></template>
