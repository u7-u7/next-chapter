<script setup lang="ts">
import{computed,onMounted,onUnmounted,ref,watch}from 'vue'
import{onBeforeRouteLeave}from 'vue-router'
import{careerPreferencesClient}from '@/api/careerPreferences'
import type{PreferencePage,PreferenceWrite}from '@/types/careerPreferences'
import{emptyPreferences,preferenceFields,preferenceConfirmed,preferenceError,validPreferences,formatAnswerCostAmount,preferenceKeys,preferenceLabels,reconcilePreferences}from './preferences'
import type{PreferenceChoice,PreferenceField}from './preferences'
import{preferenceStatus}from './preferences'
import{latestRead,requireSuccess}from './state'
import{useCareerScope}from './useCareerScope'
import CareerScopeNotice from './CareerScopeNotice.vue'
const saved=ref<PreferencePage|null>(null),fresh=ref<PreferencePage|null>(null),draft=ref(emptyPreferences()),revision=ref(0),loading=ref(false),busy=ref(false),error=ref(''),feedback=ref(''),unknown=ref(false),intent=ref<PreferenceWrite|null>(null),read=latestRead()
const conflict=ref(false), conflictChoices=ref<Partial<Record<PreferenceField,PreferenceChoice>>>({})
watch(draft,()=>{conflictChoices.value={}},{deep:true,flush:'sync'})
let alive=true,epoch=0
function clear(){epoch++;read.cancel();saved.value=null;fresh.value=null;draft.value=emptyPreferences();revision.value=0;loading.value=false;busy.value=false;unknown.value=false;conflict.value=false;intent.value=null}
const{guard:scope,changed:scopeChanged,reload:reloadScope}=useCareerScope(clear),client=careerPreferencesClient(scope)
const dailyAnswers=computed(()=>saved.value?.usage.answers)
const estimatedRequests=computed(()=>dailyAnswers.value?.estimates.reduce((total,item)=>total+item.requests,0)??0)
const dirty=computed(()=>!!saved.value&&JSON.stringify(draft.value)!==JSON.stringify(preferenceFields(saved.value.preferences)))
const review=computed(()=>saved.value&&fresh.value&&fresh.value.preferences.revision>=revision.value
 ?reconcilePreferences(saved.value.preferences,draft.value,fresh.value.preferences,conflictChoices.value):null)
function displayPreference(value:string|number|boolean){
 if(typeof value==='boolean')return value?'开启':'关闭'
 return value===''?'不设默认':value
}
function apply(value:PreferencePage){saved.value=value;draft.value=preferenceFields(value.preferences);revision.value=value.preferences.revision;fresh.value=null;unknown.value=false;conflict.value=false;intent.value=null}
function fail(e:unknown){error.value=preferenceError(e);if([401,403,404].includes(preferenceStatus(e)??0))clear()}
async function load(){
 if(!scope.ensureCurrent()||busy.value||loading.value)return
 const t=read.start()
 loading.value=true;error.value=''
 try{
  const r=requireSuccess(await client.get(t.signal))
  if(!t.isCurrent())return
  const floor=Math.max(revision.value,fresh.value?.preferences.revision??0)
  if(!validPreferences(r.data)||r.data.preferences.revision<floor)throw new Error('invalid preference response')
  if(intent.value&&preferenceConfirmed(intent.value,r.data)){
   apply(r.data);feedback.value='已核对服务器当前值与原请求一致。'
  }else if(dirty.value&&!unknown.value&&!conflict.value&&r.data.preferences.revision===revision.value){
   saved.value=r.data
   feedback.value='已刷新用量和模型目录，草稿仍可保存。'
  }else if(dirty.value||unknown.value||conflict.value){
   fresh.value=r.data;conflictChoices.value={};feedback.value='已读取最新值，当前草稿尚未替换。'
  }else apply(r.data)
 }catch(e){if(t.isCurrent())fail(e)}
 finally{if(t.isCurrent())loading.value=false}
}
async function save(){if(!scope.ensureCurrent()||busy.value||loading.value||!saved.value||unknown.value||conflict.value||fresh.value)return
 const body:PreferenceWrite={...preferenceFields(draft.value),expected_revision:revision.value};intent.value=body;busy.value=true;error.value='';const cycle=epoch
 try{const r=requireSuccess(await client.put(body));if(!validPreferences(r.data)||r.data.preferences.revision!==body.expected_revision+1||!preferenceConfirmed(body,r.data))throw new Error('invalid preference response');if(alive&&cycle===epoch&&scope.ensureCurrent()){apply(r.data);feedback.value=`个人偏好已保存为修订 ${r.data.preferences.revision}。`}}
 catch(e){if(alive&&cycle===epoch&&scope.ensureCurrent()){const s=preferenceStatus(e);conflict.value=s===409;unknown.value=s===undefined||![400,401,403,404,409,422].includes(s);if(!unknown.value)intent.value=null;fail(e)}}finally{if(alive&&cycle===epoch)busy.value=false}
}
function useLatest(){if(fresh.value&&!busy.value&&!loading.value&&scope.ensureCurrent()){apply(fresh.value);feedback.value='已载入服务器最新值。'}}
function rebase(){
 const latest=fresh.value,merged=review.value
 if(!latest||!merged?.resolved||busy.value||loading.value||!scope.ensureCurrent())return
 apply(latest)
 draft.value=merged.fields
 feedback.value='已载入核对后的草稿。请检查发送许可和额度，再明确保存。'
}
function cancel(){if(saved.value&&!busy.value&&!unknown.value){if(fresh.value)useLatest();else draft.value=preferenceFields(saved.value.preferences)}}
onBeforeRouteLeave(()=>{if(busy.value||unknown.value||dirty.value){feedback.value='请先保存、取消草稿或核对未确认的写入，再离开设置页。';return false};return true})
onMounted(load);onUnmounted(()=>{alive=false;clear()})
</script>
<template><section class="career-card preference-editor"><h2>我的模型、隐私与请求预算</h2><CareerScopeNotice v-if="scopeChanged" @reload="reloadScope"/><template v-else><p>设置只影响当前账号在当前空间的 Career 流程。保存偏好不会调用模型，也不替代每次发送前的内容披露与明确同意。</p><p v-if="loading" role="status">正在核对个人设置…</p><p v-if="error" role="alert" class="career-error">{{ error }}</p><p v-if="feedback" role="status">{{ feedback }}</p><template v-if="saved"><p>保存修订：{{ saved.preferences.revision||'尚未保存' }} · UTC 日期 {{ saved.usage.utc_date }}</p><p>本日已预留 / 可能发送：{{ saved.usage.reserved_requests }} 次；按已保存上限剩余 {{ saved.usage.remaining_requests }} 次。</p><p class="career-help">当前账号在当前空间的 Career 模型请求与 OpenViking 请求按 UTC 日期共用上限。请求获准后预留一次，超时、取消或结果不明时保留预留。实际 token 用量和金额以供应商账单为准。</p><section v-if="dailyAnswers" aria-label="本日回答用量与估算">
  <h3>本日回答用量与估算</h3>
  <p>已报告用量 {{ dailyAnswers.reported_requests }} / {{ dailyAnswers.reserved_requests }} 次，未报告 {{ dailyAnswers.reserved_requests - dailyAnswers.reported_requests }} 次。</p>
  <p v-if="dailyAnswers.reported_requests">输入 {{ dailyAnswers.prompt_tokens }} · 输出 {{ dailyAnswers.completion_tokens }} · 合计 {{ dailyAnswers.total_tokens }} token。</p>
  <p v-if="dailyAnswers.reported_failures">其中 {{ dailyAnswers.reported_failures }} 次为已报告用量的失败回答。</p>
  <ul v-if="dailyAnswers.estimates.length" aria-label="按币种汇总的估算费用">
    <li v-for="item in dailyAnswers.estimates" :key="item.currency">估算费用 {{ formatAnswerCostAmount(item.currency,item.amount_picos) }} · {{ item.requests }} 次</li>
  </ul>
  <p v-if="estimatedRequests<dailyAnswers.reserved_requests">{{ dailyAnswers.reserved_requests - estimatedRequests }} 次未取得估算金额。</p>
</section><form @submit.prevent="save"><fieldset :disabled="busy||loading||unknown"><label>已保存的默认对话模型<select v-model="draft.preferred_chat_model_id"><option value="">不设默认，逐次选择</option><option v-if="saved.preferences.preferred_chat_model_id&&!saved.models.some(m=>m.id===saved!.preferences.preferred_chat_model_id)" :value="saved.preferences.preferred_chat_model_id">已保存模型当前不可用：{{ saved.preferences.preferred_chat_model_id }}</option><option v-for="m in saved.models" :key="m.id" :value="m.id">{{ m.model_name }} · {{ m.provider }} · {{ m.destination }}</option></select></label><p v-if="!saved.models_available">允许模型目录读取失败；仍可保留 / 清空现有选择或关闭发送。</p><p v-else-if="!saved.models.length">部署尚未提供可用的允许模型。原生能力面板与业务页会单独显示可用范围。</p><label><input v-model="draft.allow_model_transmission" type="checkbox">允许 Career 在逐次明确同意后向部署允许的模型发送资料</label><label><input v-model="draft.allow_interview_memory" type="checkbox">允许模型面试使用逐次披露的已确认成长记忆</label><label>每日模型请求上限（UTC）<input v-model.number="draft.daily_model_call_limit" type="number" min="0" max="10000" required></label><p>0 表示禁止新的模型发送。降低上限不会撤回已预留或已经送达的数据；关闭上方发送权限会阻止后续发送，并中止仍在进行的本地处理，已送达部分无法撤回。</p><button type="submit" :disabled="conflict||!!fresh||!dirty&&saved.preferences.revision>0">保存个人偏好</button></fieldset></form><p v-if="unknown" role="alert">保存结果未确认，草稿与原请求已锁定。请先读取服务器当前值核对。</p><button type="button" :disabled="busy||loading" @click="load">{{ unknown||dirty||conflict?'读取最新值供核对':'刷新个人设置' }}</button><button type="button" :disabled="busy||unknown||!dirty" @click="cancel">取消草稿</button><section v-if="fresh&&review" class="preference-review" aria-labelledby="preferences-review-title">
  <h3 id="preferences-review-title">核对服务器最新设置</h3>
  <p>服务器修订 {{ fresh.preferences.revision }}。只合并你实际改过的项目。两边改得不同的项目需要逐项选择。</p>
  <ul>
    <li v-for="field in preferenceKeys" :key="field"><strong>{{ preferenceLabels[field] }}</strong>
      <p>服务器 {{ displayPreference(fresh.preferences[field]) }} · 草稿 {{ displayPreference(draft[field]) }}</p>
      <fieldset v-if="review.conflicts.includes(field)" :disabled="busy||loading">
        <legend>选择{{ preferenceLabels[field] }}</legend>
        <label><input v-model="conflictChoices[field]" :name="'preference-conflict-'+field" type="radio" value="latest">采用服务器此项</label>
        <label><input v-model="conflictChoices[field]" :name="'preference-conflict-'+field" type="radio" value="draft">保留我的此项</label>
      </fieldset>
    </li>
  </ul>
  <button type="button" :disabled="busy||loading" @click="useLatest">放弃草稿并载入服务器最新值</button>
  <button type="button" :disabled="busy||loading||!review.resolved" @click="rebase">载入核对后的草稿</button>
</section></template><button v-else type="button" :disabled="loading" @click="load">重试读取个人设置</button><p class="career-help">个人密钥在下方独立管理。原件保留策略在独立表单管理；独立资料保留与真实账单核对仍待补齐。此表只保存偏好，不自动开启外部记忆或向量模型。</p></template></section></template>
<style scoped>.preference-editor{margin-top:22px;min-width:0}.preference-editor label{display:block;margin:14px 0}.preference-editor select,.preference-editor input[type=number]{display:block;width:100%;max-width:100%;padding:10px;border:1px solid var(--c-line);border-radius:var(--app-radius-md);background:var(--c-surface);color:var(--c-text)}.preference-editor fieldset{border:0;padding:0;min-width:0}.preference-editor button{padding:8px 12px;margin:5px 8px 5px 0;border:1px solid var(--c-line);border-radius:var(--app-radius-md);background:var(--c-surface);color:var(--c-brand)}.preference-review{overflow-wrap:anywhere}.preference-review ul{padding-inline-start:20px}.preference-editor button:disabled{opacity:.55}</style>
