<script setup lang="ts">
import {onMounted,onBeforeUnmount,ref,watch} from 'vue'
import type {CareerApprovedComposition} from '../../types/careerProposal'
import type {ApprovedRewriteText} from '../../types/careerRewrite'
import type {CareerScopeGuard} from '../../views/career/scope'
import {careerRewriteClient} from '../../api/careerRewrite'
import {validApprovedText,rewriteStatus} from './rewrite'
import CareerApprovedExport from './CareerApprovedExport.vue'
const props=defineProps<{version:CareerApprovedComposition;scope:CareerScopeGuard;scopeKey:string}>(),emit=defineEmits<{sourceUnavailable:[number]}>()
const text=ref<ApprovedRewriteText|null>(null),error=ref(''),loading=ref(false);let epoch=0,abort=new AbortController()
function clear(){epoch++;abort.abort();abort=new AbortController();text.value=null;error.value='';loading.value=false}
async function load(){clear();if(!props.scope.ensureCurrent()||props.version.operation!=='rewrite')return;const n=epoch;loading.value=true;try{const value=await careerRewriteClient(props.scope).text(props.version.id,abort.signal);if(n!==epoch||!props.scope.ensureCurrent())return;if(!await validApprovedText(value,props.version))throw Error('invalid approved text');if(n===epoch&&props.scope.ensureCurrent())text.value=value}catch(e){if(n===epoch){text.value=null;error.value='无法核对该批准版本正文，已禁用下载；不使用当前草稿或旧缓存替代。';const status=rewriteStatus(e);if([401,403,404].includes(status)){clear();emit('sourceUnavailable',status)}}}finally{if(n===epoch)loading.value=false}}
watch(()=>[props.version.id,props.scopeKey,props.scope],load,{flush:'sync'});onMounted(load);onBeforeUnmount(clear)
</script>
<template><section aria-label="固定批准改写正文"><p>操作：文字改写 · 基线 {{ version.base_approved_id??'原始材料' }} · 运行 {{ version.run_id }} · 审阅 r{{ version.review_revision }} · 边界 r{{ version.boundary_revision }} · 摘要 {{ version.rewrite_digest }}</p><button :disabled="loading" @click="load">只读重新核对批准正文</button><p v-if="error" role="alert">{{ error }}</p><p v-if="loading">读取固定批准文字…</p><template v-if="text"><article v-for="block in text.blocks" :key="block.id"><h5>块 {{ block.id }}</h5><section v-for="member in block.members" :key="member.claim_id"><p>{{ member.claim_id }} · {{ member.origin==='user_accepted_model'?'用户采用的模型建议，未核实':member.origin==='manual'?'用户确认表述，非原件事实':'原文表述' }}</p><pre>{{ member.text }}</pre></section></article><p>正文已按固定版本摘要核对；接受和批准只决定采用文字，不证明资格。后续来源删除或访问撤销会阻断下载，已下载副本不会被撤回。</p><CareerApprovedExport operation="rewrite" :approved-id="version.id" :scope="scope" :scope-key="scopeKey" @source-unavailable="emit('sourceUnavailable',$event)"/></template></section></template>
<style scoped>pre{white-space:pre-wrap;overflow-wrap:anywhere}p{overflow-wrap:anywhere}article{border-top:1px solid var(--c-line);padding-block:var(--app-space-3)}</style>
