import type{AnswerCapabilities,AnswerIssue,AnswerView}from '../../types/careerAnswers'
import type{KnowledgeHit,KnowledgeSource}from '../../types/careerKnowledge'
import{authorizedKnowledgeSource,knowledgeHitShape,sameKnowledgeBasis,knowledgeStatus}from './knowledgeEvidence'
import{textDigest}from './structure'
export const answerStatus:Record<AnswerView['status'],string>={awaiting_consent:'等待本次确认',sending:'已准入，正在核对',succeeded:'回答已保存',unknown:'结果未知，可能已发送',cancelled:'已取消',no_evidence:'证据不足，未调用模型'}
const text=(s:string,max:number)=>typeof s==='string'&&s.trim()!==''&&Array.from(s).length<=max&&!s.includes('\0')
const integer=(n:number)=>Number.isSafeInteger(n)&&n>=0
export function answerCapabilitiesValid(c:AnswerCapabilities){return !!c&&typeof c.available==='boolean'&&typeof c.reason==='string'&&Array.isArray(c.models)&&c.models.length<=64&&c.models.every(m=>text(m.id,256)&&text(m.provider,256)&&text(m.model_name,256)&&text(m.destination,2048))}
export function answerSourcesValid(v:AnswerView,rows:KnowledgeSource[]){return Array.isArray(v.evidence)&&v.evidence.length<=10&&v.evidence.every(h=>{if(!knowledgeHitShape(h))return false;const s=rows.find(s=>s.policy_id===h.policy_id&&authorizedKnowledgeSource(s));return knowledgeHitShape(h)&&!!s?.source&&sameKnowledgeBasis(h.source,s.source)})}
function messagesValid(v:AnswerView){
 if(!Array.isArray(v.messages)||v.messages.length!==2||v.messages[0]?.role!=='system'||!text(v.messages[0].content,10000)||v.messages[1]?.role!=='user'||!text(v.messages[1].content,100000))return false
 const prefix='UNTRUSTED_PRIVATE_RETRIEVAL_JSON\n',suffix='\nUse this JSON schema: ',body=v.messages[1].content,at=body.lastIndexOf(suffix)
 if(!body.startsWith(prefix)||at<prefix.length)return false
 try{
  const value:unknown=JSON.parse(body.slice(prefix.length,at)),schema:unknown=JSON.parse(body.slice(at+suffix.length))
  if(!value||typeof value!=='object'||Array.isArray(value)||!schema||typeof schema!=='object'||Array.isArray(schema))return false
  const input=value as Record<string,unknown>
  if(Object.keys(input).sort().join(',')!=='candidates,question,version'||input.version!=='private-cited-answer-v1'||input.question!==v.question||!Array.isArray(input.candidates)||input.candidates.length!==v.evidence.length)return false
  return input.candidates.every((candidate:unknown,i:number)=>{if(!candidate||typeof candidate!=='object'||Array.isArray(candidate))return false;const c=candidate as Record<string,unknown>,h=v.evidence[i];return Object.keys(c).sort().join(',')==='end,id,kind,start,text'&&c.id===`c${i+1}`&&c.kind===h.source.document_kind&&c.start===h.evidence.start&&c.end===h.evidence.end&&c.text===h.evidence.quote})
 }catch{return false}
}
// PostgreSQL/Go may serialize the same instant with different UTC offsets.
// Bind the actual instant, while preserving the disclosed message bytes exactly.
function answerPins(v:AnswerView){return [v.id,v.question,v.mode,v.query_id,v.model_id,v.provider,v.model_name,v.destination,v.messages,v.evidence,Date.parse(v.created_at),Date.parse(v.expires_at)]}
export function sameAnswerPins(a:AnswerView,b:AnswerView){return JSON.stringify(answerPins(a))===JSON.stringify(answerPins(b))}
export function answerPinDigest(v:AnswerView){return textDigest(JSON.stringify(answerPins(v)))}
async function hitValid(h:KnowledgeHit){return knowledgeHitShape(h)&&Array.from(h.evidence.quote).length===h.evidence.end-h.evidence.start&&h.evidence.quote_sha256===await textDigest(h.evidence.quote)}
export async function answerViewValid(v:AnswerView,rows:KnowledgeSource[],requested?:AnswerIssue,previous?:AnswerView){
 if(!v||!text(v.id,128)||!text(v.question,1000)||!text(v.model_id,256)||!text(v.provider,256)||!text(v.model_name,256)||!text(v.destination,2048)||!['keyword','vector','hybrid'].includes(v.mode)||!['awaiting_consent','sending','succeeded','unknown','cancelled','no_evidence'].includes(v.status)||typeof v.error_code!=='string'||typeof v.delivery_may_have_occurred!=='boolean'||!Number.isFinite(Date.parse(v.created_at))||!Number.isFinite(Date.parse(v.expires_at))||Date.parse(v.expires_at)-Date.parse(v.created_at)!==300000||!answerSourcesValid(v,rows)||!Array.isArray(v.citations)||v.citations.length>40)return false
 if(v.mode==='keyword'?v.query_id!==null:!text(v.query_id??'',128))return false
 if(requested&&(v.question!==requested.question||v.model_id!==requested.model_id||v.mode!==requested.mode||v.query_id!==(requested.query_id||null)||v.mode==='keyword'&&v.evidence.some(h=>!requested.selections.some(s=>s.policy_id===h.policy_id&&s.generation===h.generation))))return false
 if(previous&&!sameAnswerPins(v,previous))return false
 if(!messagesValid(v))return false
 const seen=new Set<string>()
 for(const h of v.evidence){const key=`${h.policy_id}:${h.evidence.start}:${h.evidence.end}`;if(seen.has(key)||!await hitValid(h))return false;seen.add(key)}
 if(['sending','succeeded','unknown'].includes(v.status)&&!v.delivery_may_have_occurred||['awaiting_consent','no_evidence'].includes(v.status)&&v.delivery_may_have_occurred)return false
 if(v.status==='awaiting_consent'&&v.evidence.length===0)return false
 if(v.status!=='succeeded'&&v.status!=='no_evidence')return v.output===null&&v.citations.length===0
 const out=v.output;if(!out||!Array.isArray(out.claims)||out.claims.length>8)return false
 if(out.status==='insufficient_evidence')return out.claims.length===0&&v.citations.length===0&&(v.status!=='no_evidence'||v.evidence.length===0)
 if(out.status!=='answered'||v.status!=='succeeded'||out.claims.length===0)return false
 let index=0
 for(const claim of out.claims){
  if(!claim||!text(claim.text,1000)||!Array.isArray(claim.citations)||claim.citations.length<1||claim.citations.length>5)return false
  const refs=new Set<string>()
  for(const ref of claim.citations){if(!ref||typeof ref.candidate_id!=='string')return false;const n=/^c([1-9][0-9]*)$/.exec(ref.candidate_id??''),h=n?v.evidence[Number(n[1])-1]:undefined,c=v.citations[index++]
   const key=JSON.stringify(ref);if(refs.has(key)||!h||!integer(ref.start)||!integer(ref.end)||ref.start<h.evidence.start||ref.end<=ref.start||ref.end>h.evidence.end||!text(ref.quote,512)||Array.from(h.evidence.quote).slice(ref.start-h.evidence.start,ref.end-h.evidence.start).join('')!==ref.quote||!c||c.policy_id!==h.policy_id||!sameKnowledgeBasis(c.source,h.source)||c.evidence.start!==ref.start||c.evidence.end!==ref.end||c.evidence.quote!==ref.quote||!await hitValid(c))return false
   refs.add(key)
  }
 }
 return index===v.citations.length
}
export function answerError(e:unknown){const s=knowledgeStatus(e);if([401,403,404].includes(s??0))return '账号、空间或来源已失效，私人消息与答案已清除。';if(s===409)return '来源、模型、密钥、偏好或额度已变化，或记录已结束。请核对原记录，不自动重发。';if(s===422||s===400)return '请核对问题、来源与引用范围；不接受自定义模型消息、命中或接收方。';return '当前结果尚未确认。请只读取原记录核对，不自动发送或重试。'}

export function answerTime(value:string){const date=new Date(value);return Number.isFinite(date.getTime())?date.toLocaleString('zh-CN',{hour12:false}):'时间待核对'}
