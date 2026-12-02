<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import type { CareerScopeGuard } from './scope'
import type { RoadmapView } from '@/types/careerRoadmap'
import type { RoadmapGenerationCapabilities, RoadmapGenerationOutput } from '@/types/careerRoadmapGeneration'
import { careerRoadmapGenerationClient } from '@/api/careerRoadmapGeneration'
import { roadmapGenerationState, roadmapGenerationController, generationBlocking, generationPending, roadmapGenerationStatus } from './roadmapGeneration'
import {roadmapContent,validRoadmapSeed,validRoadmapAdjustmentSelection} from './roadmap'
import { validGeneration, capabilityReason, statusReadError } from './status'
import CareerModelPreference from '@/components/career/CareerModelPreference.vue'
const props=defineProps<{scope:CareerScopeGuard;roadmap:RoadmapView;disabled?:boolean;accessLost?:boolean}>()
const emit=defineEmits<{blocking:[boolean];busy:[boolean];proposal:[RoadmapGenerationOutput];privateGone:[];receipt:[{intentId:string;key:string;runId:string|null}|null]}>()
const state=reactive(roadmapGenerationState()),capabilities=ref<RoadmapGenerationCapabilities|null>(null),loading=ref(false),error=ref(''),model=ref(''),now=ref(Date.now())
const preferencesBlocked=ref(false)
const selectedOnly=ref(false),selectedTaskIds=ref<string[]>([])
const protectedTaskIds=computed(()=>new Set((props.roadmap.checkins??[]).map(event=>event.task_id)))
const selectionReady=computed(()=>!selectedOnly.value||validRoadmapAdjustmentSelection(props.roadmap,selectedTaskIds.value)&&selectedTaskIds.value.every(id=>!protectedTaskIds.value.has(id)))
const client=careerRoadmapGenerationClient(props.scope)
const control=roadmapGenerationController(state,client,()=>props.scope.ensureCurrent(),()=>emit('privateGone'))
let alive=true,read=0,abort=new AbortController(),timer:ReturnType<typeof setInterval>|undefined
const blocking=computed(()=>generationBlocking(state)),pending=computed(()=>generationPending(state))
const expired=computed(()=>!state.intent||!Number.isFinite(Date.parse(state.intent.expires_at))||Date.parse(state.intent.expires_at)<=now.value)
const initial=computed(()=>props.roadmap.tasks.length===0)
const runLabel=computed(()=>({running:'生成中',succeeded:'提案已生成，未保存',failed:'生成失败',cancelled:'已记录取消',unknown:'发送结果不确定'}[state.run?.status??'']??'未知状态'))
watch(()=>state.receipt,value=>{if(alive)emit('receipt',value?{...value}:null)},{deep:true,flush:'sync'})
watch(blocking,value=>emit('blocking',value),{flush:'sync'})
watch(()=>state.busy||state.cancelling,value=>emit('busy',value),{flush:'sync'})
function wipe(privateLoss=false){read++;abort.abort();capabilities.value=null;model.value='';selectedOnly.value=false;selectedTaskIds.value=[];loading.value=false;error.value='';control.clear(privateLoss)}
watch(()=>[props.roadmap.id,props.roadmap.revision,props.accessLost],()=>{wipe(!!props.accessLost);if(!props.accessLost)refreshCapabilities()},{flush:'sync'})
async function refreshCapabilities(){if(props.accessLost||!props.scope.ensureCurrent()||blocking.value)return;const ticket=++read;abort.abort();abort=new AbortController();loading.value=true;capabilities.value=null;model.value='';error.value='';try{const value=await client.capabilities(abort.signal);if(!alive||ticket!==read||!props.scope.ensureCurrent())return;if(!validGeneration(value))throw new Error('invalid');capabilities.value=value}catch(reason){if(alive&&ticket===read){error.value=statusReadError(reason);const status=roadmapGenerationStatus(reason);if([401,403,404].includes(status)){wipe(true);emit('privateGone')}}}finally{if(alive&&ticket===read)loading.value=false}}
function preview(){if(initial.value&&!validRoadmapSeed(props.roadmap.generation_seed))return;if(!selectionReady.value||preferencesBlocked.value||props.disabled||!capabilities.value?.available||!capabilities.value.models.some(m=>m.id===model.value))return;control.preview({roadmapId:props.roadmap.id,revision:props.roadmap.revision,modelId:model.value,expectedContent:roadmapContent(props.roadmap),...(selectedOnly.value?{adjustmentTaskIds:[...selectedTaskIds.value]}:{})})}
function discard(){if(state.busy||state.cancelling||state.reading)return;if(window.confirm('丢弃此页提案 / 恢复信息？这不会撤回已发送的模型请求，也不会修改已保存计划。'))control.clear()}
function loadProposal(){const proposal=control.proposal();if(!proposal||props.disabled||proposal.roadmap_id!==props.roadmap.id||proposal.base_revision!==props.roadmap.revision)return;emit('proposal',proposal)}
onMounted(()=>{refreshCapabilities();timer=setInterval(()=>{now.value=Date.now();if(expired.value)state.approved=false},500)})
onUnmounted(()=>{alive=false;clearInterval(timer);wipe();emit('blocking',false);emit('busy',false)})
</script>
<template>
 <section class="generation-panel" aria-label="AI 学习路线提案">
  <h3>{{ initial?'生成初始 30 天路线（仅提案，不自动保存）':'AI 学习路线调整提案（不自动保存）' }}</h3>
  <CareerModelPreference :scope="scope" :model-ids="capabilities?.models.map(m=>m.id)||[]" :disabled="disabled||blocking" @choose="model=$event" @blocked="preferencesBlocked=$event" />
  <p>基于已保存修订 {{ roadmap.revision }}、{{ initial?'目标草稿与固定生成依据（尚无任务 / 打卡）':'固定依据与自报记录' }}。先披露发送内容，再明确授权；成功后仍须载入编辑、核对并保存。不会新增资源网址或把打卡当作能力证明。</p>
  <p v-if="loading" role="status">读取部署能力…</p><p v-if="error" role="alert">{{ error }}</p>
  <button :disabled="loading||blocking||disabled||accessLost" @click="refreshCapabilities">重新读取能力</button>
  <p v-if="capabilities&&!capabilities.available">{{ capabilityReason(capabilities.reason) }}</p>
  <p v-if="capabilities?.available&&!capabilities.models.length">没有可用模型。</p>
  <div v-if="capabilities?.available">
   <template v-if="!initial"><label><input v-model="selectedOnly" type="checkbox" :disabled="blocking||disabled">只调整选中的未打卡任务</label><p>仍会披露并发送完整计划、依据和自报记录。选中范围只限制模型可修改的任务；未选任务保持不变，不新增、删除或重排任务。</p>
    <fieldset v-if="selectedOnly" :disabled="blocking||disabled"><legend>本次可调整任务</legend><label v-for="task in roadmap.tasks" :key="task.id"><input v-model="selectedTaskIds" type="checkbox" :value="task.id" :disabled="protectedTaskIds.has(task.id)">{{ task.title }} · {{ task.scheduled_date }}{{ protectedTaskIds.has(task.id)?'（有打卡历史，保持不变）':'' }}</label><p aria-live="polite">已选择 {{ selectedTaskIds.length }} 个任务；含进度或已撤回打卡历史的任务也不能选择。</p><p v-if="!selectionReady">请选择至少一个当前可调整任务。</p></fieldset>
   </template>
   <label>部署允许的模型<select v-model="model" :disabled="blocking||disabled"><option value="">请选择</option><option v-for="item in capabilities.models" :key="item.id" :value="item.id">{{ item.model_name }} · {{ item.provider }}</option></select></label><button :disabled="preferencesBlocked||!model||blocking||disabled||!selectionReady||initial&&!validRoadmapSeed(roadmap.generation_seed)" @click="preview">{{ initial?'生成初始 30 天路线前查看完整披露':'调整 / 重新生成前查看完整披露' }}</button>
  </div>
  <p v-if="state.busy" role="status">请求处理中；不要重复发送。模型发送后可能无法撤回。</p><p v-if="state.message" role="alert">{{ state.message }}</p>
  <section v-if="state.intent&&!state.locked"><h4>发送前核对</h4><p>模型：{{ state.intent.model_name }}；提供方：{{ state.intent.provider }}</p><p>目的地（纯文本）：{{ state.intent.destination }}</p><p>基准修订 {{ state.intent.base_revision }} · 授权到期 {{ state.intent.expires_at }}</p><p v-if="state.intent.adjustment_task_ids">冻结范围：仅调整 {{ state.intent.adjustment_task_ids.length }} 个选中任务；完整私人上下文仍在下方披露。</p><p v-if="state.intent.delivery_warning">可能已有前次发送；再次生成可能产生额外费用，不能撤回前次传输。</p><details open><summary>将发送的完整最终消息（含私人计划与选定依据）</summary><article v-for="(message,index) in state.intent.messages" :key="index"><strong>{{ message.role }}</strong><pre>{{ message.content }}</pre></article></details>
   <p v-if="expired">此披露已到期；不能继续发送。</p><label><input v-model="state.approved" type="checkbox" :disabled="expired||!!state.receipt||state.busy||disabled">我已核对全部内容与目的地，明确授权这一次模型发送；不代表保存计划。</label><button :disabled="preferencesBlocked||!state.approved||expired||!!state.receipt||state.busy||disabled" @click="control.confirm">确认发送一次</button>
  </section>
  <p v-if="state.receipt">原意图 {{ state.receipt.intentId }}<span v-if="state.receipt.runId"> · 运行 {{ state.receipt.runId }}</span>。恢复信息只在当前页面；刷新或离开会丢失。<button :disabled="state.busy||state.cancelling||state.reading||state.locked||accessLost" @click="control.refresh">只读核对原请求（不重发）</button></p>
  <p v-if="state.unknown" role="alert">结果未确认，不等于未发送或安全失败。请先只读核对原请求；不会自动新建或重发。</p>
  <p v-if="state.run">运行状态：{{ runLabel }}<span v-if="state.run.safe_code"> · {{ capabilityReason(state.run.safe_code) }}</span><span v-if="state.run.delivery_unknown"> · 可能已传输至提供方，无法保证撤回或退款。</span></p>
  <button v-if="state.receipt&&(state.busy||state.run?.status==='running')" :disabled="state.cancelling||state.reading||state.locked||accessLost" @click="control.cancel">{{ state.cancelling?'取消请求处理中…':'请求取消（不能撤回已发送内容）' }}</button>
  <p v-if="state.output?.adjustment_task_ids">本次提案仅调整原选中任务，未选任务和全部打卡历史保持不变。</p><section v-if="state.output"><h4>生成提案，尚未保存</h4><p>{{ initial?'这是初始路线提案，不含已完成进度。':'保留已有打卡关联任务。' }}请逐项核对依赖、日期、依据和资源；网址有效性未验证。</p><pre>{{ JSON.stringify(state.output.proposal,null,2) }}</pre><button :disabled="pending||disabled" @click="loadProposal">载入可编辑草稿（不保存）</button></section>
  <button v-if="blocking" :disabled="state.busy||state.cancelling||state.reading" @click="discard">明确丢弃本地提案 / 恢复信息</button>
 </section>
</template>
<style scoped>
.generation-panel{border:1px solid var(--c-line);border-radius:var(--app-radius-md);padding:var(--app-space-4);margin-block:var(--app-space-4);min-width:0}pre{white-space:pre-wrap;overflow-wrap:anywhere;max-height:28rem;overflow:auto}p{overflow-wrap:anywhere}label{display:block;margin-block:var(--app-space-3)}select{max-width:100%;background:var(--c-bg);color:var(--c-text);border:1px solid var(--c-line)}button{margin:var(--app-space-2);cursor:pointer}button:disabled{cursor:not-allowed;opacity:.6}
</style>
