import type{DailyAnswerUsage,PreferenceFields,PreferencePage,PreferenceWrite}from '../../types/careerPreferences'
import{responseStatus}from './applications'
import{mergeRevisionValue}from './state'
export function preferenceStatus(error:unknown){const e=error as {response?:{status?:number}};return responseStatus(error)??e?.response?.status}
export const preferenceFields=(p:PreferenceFields):PreferenceFields=>({preferred_chat_model_id:p.preferred_chat_model_id,allow_model_transmission:p.allow_model_transmission,allow_interview_memory:p.allow_interview_memory,daily_model_call_limit:p.daily_model_call_limit})
export const emptyPreferences=():PreferenceFields=>({preferred_chat_model_id:'',allow_model_transmission:false,allow_interview_memory:false,daily_model_call_limit:0})
export type PreferenceField = keyof PreferenceFields
export type PreferenceChoice = 'draft' | 'latest'
export const preferenceLabels: Record<PreferenceField, string> = {
 preferred_chat_model_id: '默认对话模型',
 allow_model_transmission: '模型发送许可',
 allow_interview_memory: '面试记忆许可',
 daily_model_call_limit: '每日请求上限',
}
export const preferenceKeys = Object.keys(preferenceLabels) as PreferenceField[]

export function reconcilePreferences(base: PreferenceFields, draft: PreferenceFields, latest: PreferenceFields, choices: Partial<Record<PreferenceField, PreferenceChoice>>) {
 const fields = preferenceFields(latest)
 const conflicts: PreferenceField[] = []
 function reconcile<K extends PreferenceField>(key: K) {
  const value = mergeRevisionValue(base[key], draft[key], latest[key], Object.is)
  if(value)fields[key]=value.value
  else {
   conflicts.push(key)
   if(choices[key]==='draft')fields[key]=draft[key]
  }
 }
 preferenceKeys.forEach(reconcile)
 return { fields, conflicts, resolved: conflicts.every(key => choices[key]==='draft'||choices[key]==='latest') }
}
export {formatAnswerCostAmount} from '../../types/careerAnswers'

function validDailyAnswerUsage(usage:DailyAnswerUsage|undefined, reserved:number){
 if(usage===undefined)return true
 if(!usage||![usage.reserved_requests,usage.reported_requests,usage.reported_failures,usage.prompt_tokens,usage.completion_tokens,usage.total_tokens].every(n=>Number.isSafeInteger(n)&&n>=0)||
    usage.reserved_requests>reserved||usage.reported_requests>usage.reserved_requests||usage.reported_failures>usage.reported_requests||
    usage.prompt_tokens+usage.completion_tokens!==usage.total_tokens||!Array.isArray(usage.estimates))return false
 return usage.estimates.every(item=>!!item&&typeof item.currency==='string'&&/^[A-Z]{3}$/.test(item.currency)&&
    typeof item.amount_picos==='string'&&/^(0|[1-9][0-9]{0,23})$/.test(item.amount_picos)&&
    Number.isSafeInteger(item.requests)&&item.requests>0)&&
    new Set(usage.estimates.map(item=>item.currency)).size===usage.estimates.length&&
    usage.estimates.reduce((total,item)=>total+item.requests,0)<=usage.reported_requests
}

export function validPreferences(p:PreferencePage){return !!p?.preferences&&Number.isSafeInteger(p.preferences.revision)&&p.preferences.revision>=0&&typeof p.preferences.allow_model_transmission==='boolean'&&typeof p.preferences.allow_interview_memory==='boolean'&&typeof p.preferences.preferred_chat_model_id==='string'&&Number.isSafeInteger(p.preferences.daily_model_call_limit)&&p.preferences.daily_model_call_limit>=0&&p.preferences.daily_model_call_limit<=10000&&!!p.usage&&Number.isSafeInteger(p.usage.reserved_requests)&&p.usage.reserved_requests>=0&&Number.isSafeInteger(p.usage.remaining_requests)&&p.usage.remaining_requests>=0&&Array.isArray(p.models)&&validDailyAnswerUsage(p.usage.answers,p.usage.reserved_requests)}
export function preferenceConfirmed(body:PreferenceWrite,p:PreferencePage){return p.preferences.revision>=body.expected_revision+1&&JSON.stringify(preferenceFields(p.preferences))===JSON.stringify(preferenceFields(body))}
export function preferenceError(e:unknown){const s=preferenceStatus(e);if(s===409)return '设置已被其他页面修改。草稿保留，请读取最新值核对后再保存。';if(s===422||s===400)return '请核对模型选择与每日请求上限（0–10000）。';if(s===401||s===403||s===404)return '登录或私人设置访问已失效，旧草稿已清除。';return '结果未确认。写入请求已保留，请先读取服务器当前值核对。'}
