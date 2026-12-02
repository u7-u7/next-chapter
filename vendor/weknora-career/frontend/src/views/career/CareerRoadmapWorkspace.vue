<script setup lang="ts">
import CareerDeletionImpact from '../../components/career/CareerDeletionImpact.vue'
import { reactive, ref, computed, watch, nextTick, onMounted, onUnmounted } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import { careerRoadmapClient } from '@/api/careerRoadmap'
import type { RoadmapContent, RoadmapTask, RoadmapMutation, RoadmapSource } from '@/types/careerRoadmap'
import { roadmapController, roadmapState, roadmapContent, emptyRoadmap, completedTask, civilDays, safeResource, emptyInitialRoadmap, validRoadmapSeed, roadmapSourceKey, canSaveRoadmap, validRoadmapProposal, rebaseRoadmapDraft } from './roadmap'
import { useCareerScope } from './useCareerScope'
import RoadmapGenerationPanel from './RoadmapGenerationPanel.vue'
import RoadmapResourcePanel from './RoadmapResourcePanel.vue'
import type { RoadmapGenerationOutput } from '@/types/careerRoadmapGeneration'
import RoadmapSourcePicker from './RoadmapSourcePicker.vue'
import CareerScopeNotice from './CareerScopeNotice.vue'
const generationReceipt=ref<{intentId:string;key:string;runId:string|null}|null>(null)
const generationBlocking=ref(false),generationBusy=ref(false),resourceBlocking=ref(false),resourceBusy=ref(false)
const props=defineProps<{progress?:boolean}>()
const state=reactive(roadmapState()), draft=ref<RoadmapContent|null>(null), baseline=ref(''), confirmed=ref(false)
const conflictPanel = ref<HTMLElement | null>(null), editorHeading = ref<HTMLElement | null>(null)
watch(() => state.conflict, active => { if (active) conflictPanel.value?.focus() }, { flush: 'post' })
// Consent is bound to the exact editable draft, including nested task/resource changes.
watch(draft,()=>{confirmed.value=false},{deep:true,flush:'sync'})
const checkTask=ref(''), checkDate=ref(''), checkKind=ref<'progress'|'complete'>('progress'), checkNote=ref(''), revokeReason=ref('')
const replanDate=ref(''), replanCapacity=ref(60)
function resetLocal(){draft.value=null;baseline.value='';confirmed.value=false;checkTask.value='';checkDate.value='';checkNote.value='';revokeReason.value=''}
const {guard:scope,changed,reload}=useCareerScope(()=>{control.clear();resetLocal()})
const control=roadmapController(state,careerRoadmapClient(scope),()=>scope.ensureCurrent(),resetLocal)
const dirty=computed(()=>resourceBlocking.value||!!generationReceipt.value||generationBlocking.value||deletionBlocking.value||state.busy||!!state.pending||!!state.receiptHint||!!draft.value&&JSON.stringify(draft.value)!==baseline.value||!!checkNote.value||!!revokeReason.value)
const locked=computed(()=>resourceBlocking.value||(!!generationReceipt.value&&!generationBlocking.value)||generationBlocking.value||deletionBlocking.value||changed.value||state.locked||state.busy||state.loading||!!state.pending)
const draftCanSave=computed(()=>!!draft.value&&canSaveRoadmap(draft.value,state.current))
const conflictRebase = computed(() => state.conflict && state.current && state.fresh && draft.value
 ? rebaseRoadmapDraft(state.current, draft.value, state.fresh) : null)
const days=computed(()=>civilDays(state.current?.window_start??''))
function leave(){return !dirty.value||!state.busy&&!generationBusy.value&&!resourceBusy.value&&window.confirm('存在未保存内容或原请求恢复键。离开会丢失本地草稿与恢复键，仍离开？')}
onBeforeRouteLeave(leave)
const unload=(event:BeforeUnloadEvent)=>{if(dirty.value){event.preventDefault();event.returnValue=''}}
onMounted(()=>{control.list();window.addEventListener('beforeunload',unload)})
onUnmounted(()=>{control.clear();resetLocal();window.removeEventListener('beforeunload',unload)})
async function select(id:string,revision?:number){if(!leave())return;generationReceipt.value=null;resetLocal();await control.select(id,revision);if(state.current){replanDate.value=state.current.window_start;replanCapacity.value=state.current.daily_capacity_minutes}}
function edit(create=false,initial=false){if(!leave()||locked.value||state.historical&&!create)return;generationReceipt.value=null;draft.value=create?(initial?emptyInitialRoadmap():emptyRoadmap()):state.current?roadmapContent(state.current):null;baseline.value=JSON.stringify(draft.value);confirmed.value=false;if(create)state.current=null;state.preview=null}
function loadGenerated(proposal:RoadmapGenerationOutput){if(!state.current||state.historical||state.busy||state.loading||state.locked||changed.value||state.pending||state.receiptHint||draft.value||proposal.roadmap_id!==state.current.id||proposal.base_revision!==state.current.revision||!validRoadmapProposal(state.current,proposal.proposal))return;generationReceipt.value=null;draft.value=roadmapContent(proposal.proposal);baseline.value=JSON.stringify(roadmapContent(state.current));confirmed.value=false;state.preview=null}
function closeDraft(){if(leave())resetLocal()}
function addTask(){if(!draft.value)return;draft.value.tasks.push({id:crypto.randomUUID(),title:'',description:'',skill_keys:[],estimate_minutes:30,scheduled_date:draft.value.window_start,dependency_ids:[],resources:[],source_refs:[]})}
function addSource(task:RoadmapTask,source:RoadmapSource){if(!draft.value||state.current||task.source_refs.length>=5)return;if(!task.source_refs.some(ref=>JSON.stringify(ref)===JSON.stringify(source)))task.source_refs.push(source);confirmed.value=false}
function addSeedSource(source:RoadmapSource){const seed=draft.value?.generation_seed;if(!seed||state.current||locked.value||seed.source_refs.length>=5)return;if(!seed.source_refs.some(ref=>roadmapSourceKey(ref)===roadmapSourceKey(source)))seed.source_refs.push(JSON.parse(JSON.stringify(source)) as RoadmapSource)}
function sourceLabel(source:RoadmapSource){return source.kind==='match_requirement'?`匹配材料依据：报告 ${source.report_id} / 修订 ${source.revision} / ${source.requirement_id}`:`主观面试建议：运行 ${source.run_id} / ${source.dimension_id}`}
function deleteTask(task:RoadmapTask){if(!draft.value||completedTask(state.current,task.id))return;if(state.current?.tasks.length&&draft.value.tasks.length===1){state.error='已有任务的计划不能清空回目标草稿；请先添加替换任务，再移除旧项。';return}if(draft.value.tasks.some(t=>t.dependency_ids.includes(task.id))){state.error='此任务仍被其他任务依赖，请先明确修改依赖。';return}draft.value.tasks=draft.value.tasks.filter(t=>t.id!==task.id)}
function taskLabel(id:string){return state.current?.tasks.find(t=>t.id===id)?.title??id}
function words(value:string){return value.split('、').map(s=>s.trim()).filter(Boolean)}
function text(event:Event){return (event.target as HTMLInputElement).value}
function dependency(task:RoadmapTask,id:string,event:Event){if((event.target as HTMLInputElement).checked)task.dependency_ids.push(id);else task.dependency_ids=task.dependency_ids.filter(v=>v!==id)}
function request(method:RoadmapMutation['method'],action:string,body:Record<string,unknown>,id=state.current?.id??''){return {method,id,action,body:{...body,idempotency_key:crypto.randomUUID()}}}
function discardGenerationReceipt(){if(!generationBusy.value&&window.confirm('原模型请求可能已发送。明确丢弃本页恢复信息并允许后续独立操作？不会撤回、退款或重发旧请求。'))generationReceipt.value=null}
function acknowledgeReceipt(){if(!state.locked&&window.confirm('只读记录不能证明旧请求没有执行。你已核对最新计划和历史，决定结束此页的未知请求核对并允许后续独立写入？不会自动重发旧请求。'))control.acknowledgeLostReceipt()}
function acceptFresh() {
 const merged = conflictRebase.value?.content
 if (!merged || locked.value || !window.confirm('已核对最新内容？载入双方互不冲突的修改后，请重新核对并单独保存。')) return
 if (!control.acceptFresh() || !state.current) return
 baseline.value = JSON.stringify(roadmapContent(state.current))
 draft.value = merged
 confirmed.value = false
 state.message = '已载入合并后的草稿。核对后再明确保存。'
 void nextTick(() => editorHeading.value?.focus())
}
async function recover(){await control.write();if(!state.pending&&!state.error)resetLocal()}
async function save(){if(!draft.value||!draftCanSave.value||!confirmed.value||locked.value||state.conflict||state.historical&&!!state.current)return;const body={...roadmapContent(draft.value),explicit_confirm:true,...(state.current?{expected_revision:state.current.revision}:{})};await control.write(request(state.current?'put':'post','',body));if(!state.pending&&!state.error)resetLocal()}
async function checkin(){if(!state.current||!state.current.tasks.length||state.historical||locked.value||!checkTask.value||!checkDate.value)return;await control.write(request('post','/checkins',{expected_revision:state.current.revision,task_id:checkTask.value,kind:checkKind.value,note:checkNote.value,reported_date:checkDate.value}));if(!state.pending&&!state.error){checkNote.value='';checkTask.value=''}}
async function revoke(id:string){if(!state.current||locked.value||state.historical||!revokeReason.value||!window.confirm('撤销此条自报记录？原记录和撤销理由会保留。已完成下游须先逐个撤销。'))return;await control.write(request('post',`/checkins/${encodeURIComponent(id)}/revoke`,{expected_revision:state.current.revision,reason:revokeReason.value}));if(!state.pending&&!state.error)revokeReason.value=''}
async function apply(){const p=state.preview;if(!p||!state.current||!state.current.tasks.length||locked.value||!window.confirm(`已核对下方全部日期变化？确认使用该服务器预览，已完成任务保持不变。${state.current.source_state.changed?'来源已变化：同时明确继续使用当前展示的历史固定依据。':''}`))return;await control.write(request('post','/reschedules',{expected_revision:p.base_revision,window_start:p.window_start,daily_capacity_minutes:p.daily_capacity_minutes,algorithm_version:p.algorithm_version,assignments:p.assignments,digest:p.digest,explicit_confirm:true}))}
async function remove(){if(!state.current||locked.value||state.historical)return;const result=await deletionImpact.value?.request({kind:'roadmap',id:state.current.id,expected_revision:state.current.revision,operation:'delete'});if(result){control.clear();resetLocal();await control.list()}}
function revoked(id:string){return state.current?.revocations.some(r=>r.checkin_id===id)}
const deletionImpact = ref<InstanceType<typeof CareerDeletionImpact> | null>(null)
const deletionBlocking = ref(false)
</script>
<template><CareerDeletionImpact ref="deletionImpact" :access-lost="state.locked" :scope="scope" :scope-changed="changed" @private-gone="control.privateLost()" @blocking="deletionBlocking = $event"/>
 <section class="roadmap-workspace">
  <h1>{{ props.progress?'学习打卡':'30 天学习路线' }}</h1>
  <p>可手工排计划，或先保存目标与固定依据草稿，再独立授权生成初始 30 天路线。任务与学习完成均由你确认，不代表已掌握技能。AI 提案需部署启用、逐次授权与手动保存；资源有效性未验证。</p>
  <p v-if="generationReceipt&&(changed||state.locked)">访问已变化，生成私人正文已清除。仅保留原意图 {{ generationReceipt.intentId }} 与运行 {{ generationReceipt.runId||'未读到' }}，不会跨身份重发；离开会丢失本地恢复信息。</p>
  <p v-if="generationReceipt&&!generationBlocking&&!changed">旧生成恢复信息仍保留；不会自动恢复发送或启动新请求。<button :disabled="generationBusy||state.locked" @click="discardGenerationReceipt">明确丢弃旧生成恢复信息</button></p>
  <CareerScopeNotice v-if="changed" @reload="reload" />
  <p v-if="state.error" role="alert" class="career-error">{{ state.error }}</p><p v-if="state.message" role="status">{{ state.message }}</p>
  <div v-if="state.locked"><p>私人缓存已清除；原请求恢复键仍仅保存在当前页面。重新核对不会自动提交。</p><button :disabled="state.loading" @click="control.list(0,true)">只读重新核对访问</button></div>
  <div v-if="state.pending"><p>保留原请求。恢复只重放原始请求与同一幂等键，不采用当前表单。未知结果不等于失败或撤回。</p><button :disabled="state.busy||state.locked||changed" @click="recover">核对 / 恢复原请求</button></div>
  <p v-if="state.receiptHint">访问失效前有写入请求；私人请求正文已清除，仅保留原请求标识。恢复访问后请先只读核对计划，不自动重建请求。此页无法在丢弃正文后重放原请求。只读记录也不能证明原请求未执行。<button :disabled="state.locked||state.busy" @click="acknowledgeReceipt">我已核对，明确结束未知请求核对</button></p>
  <section v-if="state.conflict" ref="conflictPanel" aria-label="并发修改核对" class="conflict-review" tabindex="-1">
   <p>请先读取最新修订。未保存的草稿仍可查看，打卡记录以服务器为准。</p>
   <button :disabled="locked" @click="control.latestConflict()">只读核对最新内容</button>
   <div v-if="state.fresh">
    <p>最新修订 {{ state.fresh.revision }}，目标 {{ state.fresh.confirmed_goal.title }}，开始 {{ state.fresh.window_start }}，预算 {{ state.fresh.daily_capacity_minutes }}</p>
    <details><summary>查看最新任务和已完成状态</summary><ul><li v-for="task in state.fresh.tasks" :key="task.id">{{ task.title }} · {{ completedTask(state.fresh, task.id) ? '已完成' : '未完成' }}</li></ul><pre>{{ JSON.stringify(state.fresh.tasks,null,2) }}</pre></details>
    <ul v-if="conflictRebase?.conflicts.length" role="status"><li v-for="(message,index) in conflictRebase.conflicts" :key="index">{{ message }}</li></ul>
    <button v-if="conflictRebase?.content" :disabled="locked" @click="acceptFresh">载入双方不冲突的修改</button>
    <button :disabled="locked" @click="select(state.fresh!.id)">{{ draft ? '放弃草稿并读取最新版本' : '放弃旧操作，读取最新后重新选择任务' }}</button>
   </div>
  </section>
  <nav class="actions"><button :disabled="locked||changed" @click="control.list(state.offset)">刷新计划列表</button><button v-if="!props.progress" :disabled="locked||changed" @click="edit(true,true)">新建 30 天目标草稿（无需预填任务）</button><button :disabled="locked||changed" @click="edit(true)">新建手动计划</button></nav>
  <p v-if="state.loading" role="status">正在读取…</p>
  <ul><li v-for="row in state.rows" :key="row.id"><button :disabled="locked" @click="select(row.id)">{{ row.title }} · 修订 {{ row.revision }}</button> <span v-if="row.task_count===0">目标草稿 · 尚无任务 / 进度</span><span v-else>自报完成 {{ row.completed_task_count }}/{{ row.task_count }}</span></li></ul>
  <p v-if="!state.loading&&!state.rows.length&&!state.locked">暂无可显示的计划。不会自动生成示例任务。</p>
  <nav class="actions"><button :disabled="locked||state.offset===0" @click="control.list(Math.max(0,state.offset-20))">上一页</button><span>共 {{ state.total }} 份</span><button :disabled="locked||state.offset+state.rows.length>=state.total" @click="control.list(state.offset+20)">下一页</button></nav>
  <form v-if="draft&&!state.locked&&!changed" @submit.prevent="save">
   <h2 ref="editorHeading" tabindex="-1">{{ draft.generation_seed?(state.current?'编辑目标 / 计划（固定生成依据不变）':'新建 30 天目标草稿'):state.current?'编辑计划':'新建人工计划' }}</h2><p>完整替换需服务器修订校验；取消不保存。不会自动导入私人来源；目标草稿需明确选择材料依据，并逐项核对日期、时区与每日预算。</p>
   <fieldset :disabled="locked"><label>目标标题<input v-model="draft.confirmed_goal.title" required></label><label>目标岗位<input v-model="draft.confirmed_goal.target_role"></label><label>技能标签（顿号分隔）<input :value="draft.confirmed_goal.skills.join('、')" @input="draft.confirmed_goal.skills=words(text($event))"></label>
   <label><input v-model="draft.confirmed_goal.user_confirmed" type="checkbox">我确认以上目标是我的自述</label>
   <label>计划时区<input v-model="draft.timezone" required placeholder="Asia/Shanghai"></label><label>开始日期<input v-model="draft.window_start" type="date" required></label><label>每日预算（分钟）<input v-model.number="draft.daily_capacity_minutes" type="number" min="1" max="720" required></label>
   <section v-if="draft.generation_seed" aria-label="初始路线固定依据与资源"><h3>初始生成固定依据与可选资源</h3><p>至少 1 个、最多 5 个不同固定来源；材料缺口 / 未知不是能力缺陷，面试建议是主观反馈。保存后这些依据和资源不可替换；模型只可复用，不会自动核验链接。</p><ul><li v-for="(source,index) in draft.generation_seed.source_refs" :key="roadmapSourceKey(source)">{{ sourceLabel(source) }} <button v-if="!state.current" type="button" @click="draft.generation_seed.source_refs.splice(index,1)">移除未保存依据</button></li></ul><RoadmapSourcePicker v-if="!state.current" :scope="scope" learning-seed :disabled="locked||draft.generation_seed.source_refs.length>=5" @choose="addSeedSource" @private-gone="control.privateLost()"/><fieldset :disabled="!!state.current"><div v-for="(resource,index) in draft.generation_seed.resources" :key="index"><label>可选资源标题<input v-model="resource.title" required></label><label>HTTPS 地址（用户提供，未核验）<input v-model="resource.url" type="url" required></label><button type="button" @click="draft.generation_seed.resources.splice(index,1)">移除未保存资源</button></div><button type="button" :disabled="draft.generation_seed.resources.length>=5" @click="draft.generation_seed.resources.push({title:'',url:''})">添加可选 HTTPS 资源（未核验）</button></fieldset><p v-if="!validRoadmapSeed(draft.generation_seed)" role="alert">请选择 1–5 个不同固定依据；可选资源须有标题和无凭据的 HTTPS 地址，最多 5 个。不会自动补依据或链接。</p><p v-if="!draft.tasks.length">当前仅保存目标草稿，不需要先编造一个任务。保存后显式读取最新版本，再单独预览并同意模型发送；提案载入编辑后还需再次保存。</p></section>
   <article v-for="task in draft.tasks" :key="task.id">
    <h3>{{ task.title||'新任务' }} <small v-if="completedTask(state.current,task.id)">已完成，内容锁定</small></h3>
    <fieldset :disabled="completedTask(state.current,task.id)"><label>标题<input v-model="task.title" required></label><label>说明<textarea v-model="task.description"></textarea></label><label>技能标签<input :value="task.skill_keys.join('、')" @input="task.skill_keys=words(text($event))"></label><label>预计分钟<input v-model.number="task.estimate_minutes" type="number" min="1" max="720" required></label><label>计划日期<input v-model="task.scheduled_date" type="date" required></label>
    <fieldset><legend>先完成这些任务（不能成环；同日可排，但须先完成依赖）</legend><label v-for="other in draft.tasks.filter(t=>t.id!==task.id)" :key="other.id"><input type="checkbox" :checked="task.dependency_ids.includes(other.id)" @change="dependency(task,other.id,$event)">{{ other.title||other.id }}</label></fieldset>
    <div v-for="(resource,index) in task.resources" :key="index"><label>资源标题<input v-model="resource.title" required></label><label>HTTPS 地址（未验证，可留空）<input v-model="resource.url"></label><button type="button" @click="task.resources.splice(index,1)">移除资源</button></div><button type="button" :disabled="task.resources.length>=5" @click="task.resources.push({title:'',url:''})">添加手动资源</button><p v-if="task.source_refs.length">已关联 {{ task.source_refs.length }} 个固定来源；保存后身份不可改变。</p><ul v-if="!state.current"><li v-for="(source,index) in task.source_refs" :key="index">{{ source.kind==='match_requirement'?source.requirement_id:source.dimension_id }}<button type="button" @click="task.source_refs.splice(index,1);confirmed=false">移除尚未保存的来源</button></li></ul><RoadmapSourcePicker v-if="!state.current" :scope="scope" :disabled="locked||task.source_refs.length>=5" @choose="addSource(task,$event)" @private-gone="control.privateLost()" /><button type="button" @click="deleteTask(task)">移除任务</button></fieldset>
   </article>
   <button type="button" :disabled="draft.tasks.length>=100" @click="addTask">{{ draft.generation_seed&&!draft.tasks.length?'可选：添加手动任务（初始生成不需要）':'添加任务' }}</button><label><input v-model="confirmed" type="checkbox">我已核对目标、日期、时区、预算、固定依据及任务 / 未验证资源，明确保存（不授权模型发送）<span v-if="state.current?.source_state.changed">，并确认继续使用已变化的历史固定依据</span></label><button type="submit" :disabled="!confirmed||!draft.confirmed_goal.user_confirmed||!draftCanSave||state.conflict||state.historical&&!!state.current||!!state.receiptHint">{{ draft.generation_seed&&!draft.tasks.length?'保存目标草稿（不生成、不发送模型）':'保存私有计划' }}</button></fieldset><button type="button" :disabled="state.busy" @click="closeDraft">取消编辑（不保存）</button>
  </form>
  <section v-if="state.current&&!state.locked&&!changed&&!draft">
   <h2>{{ state.current.confirmed_goal.title }} · 修订 {{ state.current.revision }}</h2><p>{{ state.current.timezone }} · {{ state.current.window_start }} 起 30 个民用日 · 每日 {{ state.current.daily_capacity_minutes }} 分钟</p>
   <p v-if="!state.current.tasks.length" role="status">目标草稿：尚未形成任务或进度，不能打卡或再排程。请在学习路线页生成初始提案，载入编辑后明确保存；保存提案前不算完成路线。</p><section v-if="state.current.generation_seed"><h3>创建时固定的生成依据</h3><ul><li v-for="source in state.current.generation_seed.source_refs" :key="roadmapSourceKey(source)">{{ sourceLabel(source) }}</li></ul><p v-for="(resource,index) in state.current.generation_seed.resources" :key="index">{{ resource.title }} · {{ resource.url }} · 用户提供，未核验</p></section><p v-if="state.historical">历史快照，只读；来源状态是现在的访问状态。</p><p v-if="state.current.source_state.changed">来源已变化；固定旧来源未自动更新。请明确核对，不能把缺少证据当作已证实的技能差距。</p>
   <RoadmapGenerationPanel v-if="!props.progress&&!state.historical" :scope="scope" :roadmap="state.current" :access-lost="changed||state.locked" :disabled="resourceBlocking||deletionBlocking||state.busy||state.loading||!!state.pending||!!state.receiptHint" @blocking="generationBlocking=$event" @busy="generationBusy=$event" @private-gone="control.privateLost()" @proposal="loadGenerated" @receipt="generationReceipt=$event" />
   <RoadmapResourcePanel v-if="!state.historical" :scope="scope" :roadmap="state.current" :access-lost="changed||state.locked" :disabled="generationBlocking||deletionBlocking||state.busy||state.loading||!!state.pending||!!state.receiptHint||!!generationReceipt" @blocking="resourceBlocking=$event" @busy="resourceBusy=$event" @private-gone="control.privateLost()"/>
   <nav class="actions"><button :disabled="locked||state.historical" @click="edit()">{{ state.current.tasks.length?'编辑任务':'编辑目标草稿' }}</button><button :disabled="locked" @click="select(state.current!.id)">读取最新版本</button><button :disabled="locked" @click="control.history()">查看版本历史</button><button :disabled="locked||state.historical" @click="remove">删除计划</button></nav>
   <ul><li v-for="revision in state.history" :key="revision.revision"><button :disabled="locked" @click="select(state.current!.id,revision.revision)">修订 {{ revision.revision }}</button> {{ revision.operation }} · {{ revision.created_at }}（原时区）</li></ul>
   <nav v-if="state.historyTotal" class="actions"><button :disabled="locked||state.historyOffset===0" @click="control.history(Math.max(0,state.historyOffset-20))">历史上一页</button><span>共 {{ state.historyTotal }} 个版本</span><button :disabled="locked||state.historyOffset+state.history.length>=state.historyTotal" @click="control.history(state.historyOffset+20)">历史下一页</button></nav>
   <template v-if="!props.progress&&state.current.tasks.length"><h3>30 天日历（无任务的日期为休息日）</h3><details v-for="day in days" :key="day"><summary>{{ day }} · {{ state.current.tasks.filter(t=>t.scheduled_date===day).length }} 项</summary><p v-for="task in state.current.tasks.filter(t=>t.scheduled_date===day)" :key="task.id">{{ task.title }} · {{ task.estimate_minutes }} 分钟 · {{ completedTask(state.current,task.id)?'用户自报完成':'未完成' }}</p></details><h3>窗口外已完成历史</h3><p v-for="task in state.current.tasks.filter(t=>!days.includes(t.scheduled_date)&&completedTask(state.current,t.id))" :key="task.id">{{ task.scheduled_date }} · {{ task.title }}</p></template>
   <h3 v-if="state.current.tasks.length">任务与资源</h3><article v-for="task in state.current.tasks" :key="task.id"><h4>{{ task.title }} · {{ completedTask(state.current,task.id)?'用户自报完成':'未完成' }}</h4><p>{{ task.description }}</p><p>依赖：{{ task.dependency_ids.map(taskLabel).join('、')||'无' }}</p><p v-for="(resource,index) in task.resources" :key="index"><a v-if="safeResource(resource.url)" :href="safeResource(resource.url)!" target="_blank" rel="noopener noreferrer" referrerpolicy="no-referrer">{{ resource.title }}</a><span v-else>{{ resource.title }} {{ resource.url }}</span> · 用户提供，未验证</p><p v-if="task.source_refs.length">包含 {{ task.source_refs.length }} 个服务器绑定的固定私有来源引用；非能力证明。</p></article>
   <section v-if="state.current.tasks.length&&!state.historical&&!props.progress"><h3>再排程：先预览，再明确应用</h3><label>新窗口开始<input v-model="replanDate" type="date" :disabled="locked" @input="control.dropPreview()"></label><label>每日分钟<input v-model.number="replanCapacity" type="number" min="1" max="720" :disabled="locked" @input="control.dropPreview()"></label><button :disabled="locked" @click="control.preview(replanDate,replanCapacity)">请求服务器预览（不保存）</button><section v-if="state.preview"><p>基于修订 {{ state.preview.base_revision }}。窗口内已完成任务仍占原预算；无法完整排入会失败，不截断任务。</p><ul><li v-for="assignment in state.preview.assignments" :key="assignment.task_id">{{ taskLabel(assignment.task_id) }}：{{ state.current.tasks.find(t=>t.id===assignment.task_id)?.scheduled_date }} → {{ assignment.scheduled_date }}</li></ul><button :disabled="locked" @click="apply">核对并应用此预览</button><button :disabled="state.busy" @click="control.dropPreview()">取消预览（不保存）</button></section></section>
   <form v-if="state.current.tasks.length&&props.progress&&!state.historical" @submit.prevent="checkin"><h3>登记自报学习记录</h3><fieldset :disabled="locked"><label>任务<select v-model="checkTask" required><option value="">请选择</option><option v-for="task in state.current.tasks" :key="task.id" :value="task.id">{{ task.title }}</option></select></label><label>自报日期（{{ state.current.timezone }}）<input v-model="checkDate" type="date" required></label><label>类型<select v-model="checkKind"><option value="progress">进度说明（不算完成）</option><option value="complete">我确认已完成</option></select></label><label>说明<textarea v-model="checkNote"></textarea></label><button type="submit">明确提交自报记录</button></fieldset></form>
   <h3 v-if="state.current.tasks.length">自报记录与撤销历史</h3><p v-if="state.current.tasks.length&&!state.current.checkins.length">尚无打卡记录。</p><label v-if="props.progress&&!state.historical">撤销理由<textarea v-model="revokeReason" :disabled="locked"></textarea></label><article v-for="entry in state.current.checkins" :key="entry.id"><p>{{ taskLabel(entry.task_id) }} · {{ entry.kind==='complete'?'自报完成':'进度说明' }} · 自报 {{ entry.reported_date }} · 登记 {{ entry.created_at }}（原时区）</p><p>{{ entry.note }}</p><p v-if="revoked(entry.id)">已撤销（原事件保留）</p><button v-else-if="props.progress&&!state.historical" :disabled="locked||!revokeReason" @click="revoke(entry.id)">确认撤销此记录</button><p v-for="reversal in state.current.revocations.filter(r=>r.checkin_id===entry.id)" :key="reversal.id">撤销理由：{{ reversal.reason }} · {{ reversal.created_at }}</p></article>
  </section>
 </section>
</template>
<style scoped>
.roadmap-workspace{display:grid;gap:var(--app-space-4);color:var(--c-text)}
.actions{display:flex;flex-wrap:wrap;gap:var(--app-space-3);align-items:center}
fieldset,article{border:1px solid var(--c-line);border-radius:var(--app-radius-md);padding:var(--app-space-4);margin-block:var(--app-space-3);min-width:0}
label{display:block;margin-block:var(--app-space-3)}
input:not([type=checkbox]),textarea,select{display:block;max-width:100%;width:100%;box-sizing:border-box;background:var(--c-bg);color:var(--c-text);border:1px solid var(--c-line);padding:var(--app-space-2)}
button{cursor:pointer}button:disabled{cursor:not-allowed;opacity:.6}p,li{overflow-wrap:anywhere}textarea{min-height:5em}
.conflict-review{min-width:0}.conflict-review pre{white-space:pre-wrap;overflow-wrap:anywhere;max-height:24rem;overflow:auto}
</style>
