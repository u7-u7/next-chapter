<script setup lang="ts">
import {computed,onMounted,onUnmounted,ref} from 'vue'
import {onBeforeRouteLeave} from 'vue-router'
import {careerKnowledgeClient} from '@/api/careerKnowledge'
import type {KnowledgeCapabilities,KnowledgeHit,KnowledgeOriginal,KnowledgePublish,KnowledgeSource} from '@/types/careerKnowledge'
import {useCareerScope} from './useCareerScope'
import CareerScopeNotice from './CareerScopeNotice.vue'
import KnowledgeSourcePicker from './KnowledgeSourcePicker.vue'
import CareerVectorKnowledge from './CareerVectorKnowledge.vue'
import CareerAnswerKnowledge from './CareerAnswerKnowledge.vue'
import CareerResearchKnowledge from './CareerResearchKnowledge.vue'
import {latestRead,requireSuccess} from './state'
import {knowledgeError,knowledgeIndexLabels,knowledgeStatus,knowledgePublish,knowledgeHitShape,loadKnowledgeOriginal,searchableSource,citationSourceMatches,validateKnowledgeHit} from './knowledge'
import {extractionLocator,extractionPoll} from './extraction'
const capabilities=ref<KnowledgeCapabilities|null>(null),rows=ref<KnowledgeSource[]>([]),total=ref(0),offset=ref(0),loading=ref(false),listValid=ref(false),error=ref(''),feedback=ref(''),busy=ref(false),pickerKey=ref(0)
const candidate=ref<KnowledgeOriginal|null>(null),confirmed=ref(false),intent=ref<KnowledgePublish|null>(null),unknown=ref(false),selected=ref<string[]>([]),query=ref(''),topK=ref(5),hits=ref<KnowledgeHit[]>([]),searched=ref(false),searching=ref(false),preview=ref<{original:KnowledgeOriginal;hit:KnowledgeHit}|null>(null),previewLoading=ref(false),revoke=ref<KnowledgeSource|null>(null),revokeConfirm=ref(false)
const capRead=latestRead(),listRead=latestRead(),searchRead=latestRead(),previewRead=latestRead(),poll=extractionPoll()
const pendingCitation = ref<KnowledgeHit | null>(null)
let mounted=true
function clearHits(){searchRead.cancel();previewRead.cancel();hits.value=[];preview.value=null;pendingCitation.value=null;searched.value=false;searching.value=false;previewLoading.value=false}
function clearPrivate(){capRead.cancel();listRead.cancel();poll.stop();clearHits();capabilities.value=null;rows.value=[];candidate.value=null;intent.value=null;confirmed.value=false;unknown.value=false;selected.value=[];query.value='';revoke.value=null;revokeConfirm.value=false;busy.value=false;loading.value=false;listValid.value=false;pickerKey.value++}
const {guard:scope,changed:scopeChanged,reload:reloadScope}=useCareerScope(clearPrivate),client=careerKnowledgeClient(scope)
const active=computed(()=>rows.value.filter(searchableSource)),canSearch=computed(()=>capabilities.value?.available&&listValid.value&&!busy.value&&!loading.value&&!searching.value&&selected.value.length>0&&selected.value.length<=20&&query.value.trim()!==''&&selected.value.every(id=>active.value.some(s=>s.policy_id===id)))
const segments=computed(()=>{if(!preview.value)return {before:'',selected:'',after:''};const r=Array.from(preview.value.original.text),e=preview.value.hit.evidence;return {before:r.slice(0,e.start).join(''),selected:r.slice(e.start,e.end).join(''),after:r.slice(e.end).join('')}})
function fail(e:unknown){error.value=knowledgeError(e);listValid.value=false;clearHits();if([401,403,404].includes(knowledgeStatus(e)??0)){clearPrivate();feedback.value='访问或来源已失效，私人原文与引用已清除。'}}
function choose(value:KnowledgeOriginal|null){candidate.value=value;confirmed.value=false;intent.value=null;unknown.value=false}
async function loadCapabilities(){if(!scope.ensureCurrent())return;const t=capRead.start();try{const r=requireSuccess(await client.capabilities(t.signal));if(t.isCurrent())capabilities.value=r.data}catch(e){if(t.isCurrent()){capabilities.value=null;fail(e)}}}
async function load(next=offset.value){
 if(!scope.ensureCurrent()||loading.value||busy.value)return
 const t=listRead.start();loading.value=true;error.value=''
 try {
  const r=requireSuccess(await client.sources(next,t.signal))
  if(!t.isCurrent())return
  rows.value=r.data;total.value=r.total;offset.value=next;listValid.value=true
  const allowed=new Set(r.data.filter(searchableSource).map(s=>s.policy_id))
  const citation=preview.value?.hit??pendingCitation.value
  if(selected.value.some(id=>!allowed.has(id))||hits.value.some(h=>!allowed.has(h.policy_id))||
     citation&&!r.data.some(source=>citationSourceMatches(citation,source))){
   clearHits();selected.value=selected.value.filter(id=>allowed.has(id));feedback.value='来源授权或索引状态已变化，请重新检索。'
  }
 }catch(e){if(t.isCurrent())fail(e)}
 finally{if(t.isCurrent()){loading.value=false;if(mounted&&scope.ensureCurrent())poll.schedule(()=>void load(),5000)}}
}
async function publish(){if(!scope.ensureCurrent()||busy.value||!confirmed.value||(!candidate.value&&!intent.value)||!capabilities.value?.available)return
 if(!intent.value&&candidate.value)intent.value=knowledgePublish(candidate.value)
 const body=intent.value;if(!body)return;busy.value=true;error.value='';try{const r=requireSuccess(await client.publish(body));if(scope.ensureCurrent()){feedback.value=`已核对发布，原文片段 ${r.data.chunk_count} 个。`;choose(null);pickerKey.value++;unknown.value=false}}catch(e){if(scope.ensureCurrent()){const status=knowledgeStatus(e);unknown.value=status===undefined||![400,401,403,404,409,413,422].includes(status);fail(e)}}finally{if(scope.ensureCurrent()){busy.value=false;await load()}}}
function changeSelection(){clearHits()}
async function search(){if(!scope.ensureCurrent()||!canSearch.value)return;clearHits();const t=searchRead.start();searching.value=true;error.value='';try{const chosen=selected.value.map(id=>({policy_id:id,generation:1}));const r=requireSuccess(await client.search({selections:chosen,query:query.value,top_k:topK.value},t.signal));if(t.isCurrent()){if(!Array.isArray(r.data)||r.data.some(h=>!knowledgeHitShape(h)||!chosen.some(s=>s.policy_id===h.policy_id&&s.generation===h.generation)))throw {status:404};hits.value=r.data;searched.value=true}}catch(e){if(t.isCurrent())fail(e)}finally{if(t.isCurrent())searching.value=false}}
async function showCitation(hit:KnowledgeHit){
 if(!scope.ensureCurrent()||busy.value)return
 preview.value=null
 const t=previewRead.start()
 pendingCitation.value=hit;previewLoading.value=true
 try {
  const source=requireSuccess(await client.source(hit.policy_id,t.signal)).data
  if(!t.isCurrent())return
  if(!citationSourceMatches(hit,source))throw {status:404}
  const b=hit.source
  const original=await loadKnowledgeOriginal(scope,b.document_kind,b.document_id,b.version_id,b.extraction_run_id,t.signal)
  if(!t.isCurrent())return
  if(!await validateKnowledgeHit(hit,source,original))throw {status:404}
  if(!t.isCurrent())return
  // The original can still be readable to its owner after retrieval consent is revoked.
  const latest=requireSuccess(await client.source(hit.policy_id,t.signal)).data
  if(!citationSourceMatches(hit,latest))throw {status:404}
  if(t.isCurrent()&&scope.ensureCurrent())preview.value={original,hit}
 }catch(e){if(t.isCurrent())fail(e)}
 finally{if(t.isCurrent()){pendingCitation.value=null;previewLoading.value=false}}
}
async function revokeSource(){if(!scope.ensureCurrent()||busy.value||!revoke.value||!revokeConfirm.value)return;const target=revoke.value;busy.value=true;clearHits();error.value='';try{requireSuccess(await client.revoke(target.policy_id,target.generation));if(scope.ensureCurrent()){feedback.value='检索授权已撤销，在线清理由后台验证；原件状态请到原件管理核对。';selected.value=selected.value.filter(id=>id!==target.policy_id);revoke.value=null;revokeConfirm.value=false}}catch(e){if(scope.ensureCurrent())fail(e)}finally{if(scope.ensureCurrent()){busy.value=false;await load()}}}
function focus(){if(!busy.value){void load();void loadCapabilities()}}
onBeforeRouteLeave(()=>!busy.value)
onMounted(()=>{void loadCapabilities();void load();window.addEventListener('focus',focus)})
onUnmounted(()=>{mounted=false;clearPrivate();window.removeEventListener('focus',focus)})
</script>
<template><div class="knowledge-page"><CareerScopeNotice v-if="scopeChanged" @reload="reloadScope"/><template v-else><header class="career-page-header"><div><p class="career-eyebrow">PRIVATE SOURCE SEARCH</p><h1>个人知识库</h1><p>从你明确授权的私有简历与 JD 中检索原文，核对引用和版本。</p></div><button type="button" :disabled="busy||loading" @click="loadCapabilities();load()">刷新状态</button></header><p class="career-notice">关键词检索不调用模型。文本向量与查询在下方单独披露、确认和记账；回答发送在独立问答区核对完整消息后确认；研究区逐轮核对并确认发送，不发送到 OpenViking。</p><p v-if="capabilities&&!capabilities.available" role="status">私有检索服务尚未就绪。你仍可查看来源状态或撤销授权。</p><p v-if="error" role="alert" class="career-error">{{ error }}</p><p v-if="feedback" role="status">{{ feedback }}</p><CareerVectorKnowledge :scope="scope" :rows="rows" :list-valid="listValid" :locked="busy||loading" @citation="showCitation" @private-gone="fail({status:404})"/><CareerAnswerKnowledge :scope="scope" :rows="rows" :list-valid="listValid" :locked="busy||loading" :keyword-ready="!!capabilities?.keyword" @citation="showCitation" @private-gone="fail({status:404})"/><CareerResearchKnowledge :scope="scope" :rows="rows" :list-valid="listValid" :locked="busy||loading" @citation="showCitation" @private-gone="fail({status:404})"/><KnowledgeSourcePicker :key="pickerKey" :scope="scope" :disabled="busy||unknown||!capabilities?.available" @selected="choose" @private-gone="fail({status:404})"/><section v-if="candidate||intent" class="career-card"><h2>核对后授权发布</h2><template v-if="candidate"><p>{{ candidate.version.title }} · 原件版本 {{ candidate.version.version_number }}</p><details><summary>查看将建立索引的完整原文</summary><pre>{{ candidate.text }}</pre></details></template><p>原文片段仅用于当前账号在当前空间的私有检索。可随时撤销；原件版本不会被改写。</p><label><input v-model="confirmed" type="checkbox" :disabled="busy||unknown">我明确同意将此原文版本发布到我的私有检索索引</label><button type="button" :disabled="busy||!confirmed||!capabilities?.available" @click="publish">{{ unknown?'用原请求核对 / 重试':'确认授权并发布' }}</button><p v-if="unknown" role="alert">发布结果尚未确认，原请求和幂等键已保留。请用同一请求核对，避免重复操作。</p><button type="button" :disabled="busy" @click="choose(null)">{{ unknown?'关闭本地预览（不撤销已有授权，列表仍需核对）':'取消' }}</button></section><section class="career-card"><h2>我的来源</h2><p v-if="loading" role="status">正在核对来源状态…</p><p v-if="!loading&&!error&&!rows.length">尚未授权来源，请先选择原件并确认发布。</p><ul class="knowledge-sources"><li v-for="row in rows" :key="row.policy_id"><label><input v-model="selected" type="checkbox" :value="row.policy_id" :disabled="busy||!searchableSource(row)" @change="changeSelection">{{ row.title||'已撤销或授权已过期的来源' }} <small>{{ row.policy_id.slice(0,8) }}</small></label><p>{{ row.source?`${row.source.document_kind==='job'?'岗位 JD':'简历'} · 版本 ${row.source.version_id.slice(0,8)}`:'原文引用已不可用' }} · {{ knowledgeIndexLabels[row.index_state]||'需要核对' }} · {{ row.chunk_count }} 个片段</p><p v-if="row.authority==='expired'">授权快照已过期。可先撤销，再重新核对原文授权。</p><p v-if="row.search_blocked">同一语料有待清理内容，后台验证后恢复检索。</p><button v-if="row.status==='active'" type="button" :disabled="busy" @click="revoke=row;revokeConfirm=false">撤销检索授权</button></li></ul><nav aria-label="来源分页"><span>共 {{ total }} 份</span><button type="button" :disabled="busy||loading||offset===0" @click="load(Math.max(0,offset-20))">上一页</button><button type="button" :disabled="busy||loading||offset+rows.length>=total" @click="load(offset+20)">下一页</button></nav><div v-if="revoke" class="career-notice"><p>撤销 {{ revoke.title||revoke.policy_id.slice(0,8) }} 的检索授权？这会立即阻断该授权的检索，并删除依赖此来源的问答与研究记录；已用额度等最小事实保留。原件需另行管理，后台随后验证索引清理。</p><label><input v-model="revokeConfirm" type="checkbox" :disabled="busy">我确认撤销授权并删除依赖的问答与研究记录</label><button type="button" :disabled="busy||!revokeConfirm" @click="revokeSource">确认撤销</button><button type="button" :disabled="busy" @click="revoke=null;revokeConfirm=false">取消</button></div></section><form class="career-card" @submit.prevent="search"><h2>检索所选原文</h2><p>已选 {{ selected.length }} 份，最多 20 份；仅检索本页明确选择的来源。</p><label>查询内容<input v-model="query" :disabled="busy||searching" maxlength="4096" required @input="clearHits"></label><label>返回片段数<input v-model.number="topK" type="number" min="1" max="20" :disabled="busy||searching" @input="clearHits"></label><button type="submit" :disabled="!canSearch">{{ searching?'正在检索…':'检索原文' }}</button><p>原生相关性分数仅用于本次排序，不是语义准确率或录用概率。</p><p v-if="searched&&!hits.length" role="status">没有找到匹配原文；请调整查询或来源，不生成替代答案。</p><article v-for="(hit,index) in hits" :key="`${hit.policy_id}:${hit.evidence.start}:${hit.evidence.end}`" class="knowledge-hit"><h3>片段 {{ index+1 }} · 版本 {{ hit.source.version_id.slice(0,8) }}</h3><pre>{{ hit.evidence.quote }}</pre><p>原文字符 [{{ hit.evidence.start }}, {{ hit.evidence.end }}) · {{ hit.evidence.coverage==='full'?'位置已覆盖':hit.evidence.coverage==='partial'?'位置部分覆盖':'位置未知' }}</p><button type="button" :disabled="busy||previewLoading" @click="showCitation(hit)">核对来源与原文定位</button></article></form><section v-if="previewLoading" role="status">正在重新核对引用来源…</section><section v-if="preview" class="career-card"><h2>引用原文核对</h2><p>{{ preview.original.version.title }} · 原件版本 {{ preview.original.version.version_number }}</p><p>原文字符 [{{ preview.hit.evidence.start }}, {{ preview.hit.evidence.end }}) · {{ preview.hit.evidence.coverage==='full'?'定位覆盖完整':preview.hit.evidence.coverage==='partial'?'定位部分覆盖':'物理位置覆盖未知' }}</p><p v-for="(locator,index) in preview.hit.evidence.locators" :key="index">{{ extractionLocator({start:preview.hit.evidence.start,end:preview.hit.evidence.end,locator}) }}</p><pre>{{ segments.before }}<mark>{{ segments.selected }}</mark>{{ segments.after }}</pre><button type="button" @click="preview=null">关闭原文</button></section></template></div></template>
<style scoped>
.knowledge-page :deep(label){display:block;margin:12px 0}.knowledge-page :deep(select){display:block;width:100%;padding:10px 12px;border:1px solid var(--c-line);border-radius:var(--app-radius-md);background:var(--c-surface);color:var(--c-text)}.knowledge-page :deep(button){min-height:36px;padding:7px 12px;border:1px solid var(--c-line);border-radius:var(--app-radius-md);background:var(--c-surface);color:var(--c-brand)}.knowledge-page :deep(button:hover:not(:disabled)){background:var(--c-brand-soft);border-color:var(--c-brand)}.knowledge-page :deep(button:disabled){opacity:.55}.knowledge-page button[type=submit]{background:var(--c-brand);color:var(--c-surface)}
.knowledge-page{display:grid;gap:18px}.knowledge-page label{display:block;margin:12px 0}.knowledge-page input:not([type=checkbox]),.knowledge-page select{display:block;max-width:100%;width:100%;box-sizing:border-box;padding:9px;border:1px solid var(--c-line);border-radius:8px;background:var(--c-surface);color:inherit}.knowledge-page button{margin:4px 8px 4px 0}.knowledge-page pre{white-space:pre-wrap;overflow-wrap:anywhere;max-height:420px;overflow:auto;font:inherit;line-height:1.7}.knowledge-sources{list-style:none;padding:0}.knowledge-sources>li,.knowledge-hit{border-top:1px solid var(--c-line);padding:14px 0}.knowledge-page small{overflow-wrap:anywhere}.knowledge-page nav{display:flex;gap:8px;flex-wrap:wrap;align-items:center}.knowledge-page mark{background:#ffe79a;color:#242424}@media(max-width:600px){.knowledge-page button{max-width:100%;white-space:normal}.knowledge-page pre{max-height:300px}}
</style>
