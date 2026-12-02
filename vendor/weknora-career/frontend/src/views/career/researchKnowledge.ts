import type {ResearchAction,ResearchCapabilities,ResearchHit,ResearchInput,ResearchStart,ResearchStep,ResearchStepView,ResearchSummary,ResearchView,ResearchCandidate} from '../../types/careerResearch'
import type {KnowledgeHit,KnowledgeSource} from '../../types/careerKnowledge'
import {answerCapabilitiesValid,answerError,answerTime} from './answerKnowledge'
import {authorizedKnowledgeSource,knowledgeHitShape,sameKnowledgeBasis} from './knowledgeEvidence'
import {textDigest} from './structure'
export {answerTime as researchTime,answerError as researchError}
export const researchStatus={open:'可预览下一轮',sending:'本轮已准入，正在执行',tool_pending:'模型动作已保存，待本地读取',answered:'带引用回答已保存',insufficient_evidence:'证据不足',unknown:'结果未知，可能已发送',cancelled:'已取消'}
export const researchStepStatus={awaiting_consent:'等待本轮确认',sending:'正在执行本轮',tool_pending:'待恢复本地读取',succeeded:'本轮已保存',unknown:'本轮结果未知',cancelled:'本预览或执行已取消'}
export const researchTools={career_search_private_sources:'检索所选原文',career_read_private_range:'读取原文范围',career_read_confirmed_query:'重读已确认查询'}
const object=(v:unknown):v is Record<string,unknown>=>!!v&&typeof v==='object'&&!Array.isArray(v)
const exact=(v:object,keys:string[])=>Object.keys(v).sort().join(',')===[...keys].sort().join(',')
const integer=(n:unknown,min=0,max=1048576):n is number=>typeof n==='number'&&Number.isSafeInteger(n)&&n>=min&&n<=max
const text=(v:unknown,max:number):v is string=>typeof v==='string'&&v.trim()!==''&&Array.from(v).length<=max&&!v.includes('\0')
const time=(s:unknown):s is string=>typeof s==='string'&&Number.isFinite(Date.parse(s))
const uuid=(s:unknown):s is string=>typeof s==='string'&&/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(s)&&s!=='00000000-0000-0000-0000-000000000000'
const digest=(s:unknown):s is string=>typeof s==='string'&&/^[0-9a-f]{64}$/.test(s)
function canonical(v:unknown):unknown{return Array.isArray(v)?v.map(canonical):object(v)?Object.fromEntries(Object.keys(v).sort().map(k=>[k,canonical(v[k])])):v}
const same=(a:unknown,b:unknown)=>JSON.stringify(canonical(a))===JSON.stringify(canonical(b))
function sameStep(a:ResearchStep,b:ResearchStep){return Object.keys(a).every(k=>{const key=k as keyof ResearchStep,x=a[key],y=b[key];return ['created_at','expires_at','completed_at'].includes(k)&&x!==null&&y!==null?time(x)&&time(y)&&Date.parse(x)===Date.parse(y):same(x,y)})}
export function researchCapabilitiesValid(c:ResearchCapabilities){return answerCapabilitiesValid(c)&&c.max_steps===8}
export function researchSummaryValid(v:ResearchSummary){return !!v&&uuid(v.id)&&text(v.question,1000)&&text(v.model_id,256)&&Object.hasOwn(researchStatus,v.status)&&integer(v.revision,1)&& (v.head_step_id===null||uuid(v.head_step_id))&&time(v.created_at)&&time(v.updated_at)&&Date.parse(v.updated_at)>=Date.parse(v.created_at)}
export function researchSourcesValid(v:ResearchStart,rows:KnowledgeSource[]){return Array.isArray(v.selections)&&v.selections.length>0&&v.selections.length<=20&&new Set(v.selections.map(s=>s.policy_id)).size===v.selections.length&&v.selections.every(s=>uuid(s.policy_id)&&s.generation===1&&rows.some(r=>r.policy_id===s.policy_id&&authorizedKnowledgeSource(r)))&&Array.isArray(v.query_ids)&&v.query_ids.length<=20&&new Set(v.query_ids).size===v.query_ids.length&&v.query_ids.every(uuid)}
export function researchAuthorizationStamp(rows:KnowledgeSource[]){return JSON.stringify(canonical([...rows].sort((a,b)=>a.policy_id.localeCompare(b.policy_id)).map(r=>[r.policy_id,r.generation,r.status,r.authority,r.source])))}
function toolValid(a:ResearchAction,v:Pick<ResearchStart,'selections'|'query_ids'>){
 if(a.action!=='tool'||!exact(a,['action','tool','arguments'])||!object(a.arguments))return false
 const x=a.arguments
 switch(a.tool){
  case 'career_search_private_sources':return exact(x,['query','limit'])&&text(x.query,1000)&&integer(x.limit,1,10)
  case 'career_read_private_range':return exact(x,['source','start','end'])&&integer(x.source,1,v.selections.length)&&integer(x.start)&&integer(x.end,x.start+1)&&x.end-x.start<=512
  case 'career_read_confirmed_query':return exact(x,['query'])&&integer(x.query,1,v.query_ids.length)
  default:return false
 }
}
function finalValid(a:ResearchAction){
 if(a.action!=='final'||!exact(a,['action','answer'])||!object(a.answer)||!exact(a.answer,['status','claims'])||!Array.isArray(a.answer.claims)||a.answer.claims.length>8)return false
 if(a.answer.status==='insufficient_evidence')return a.answer.claims.length===0
 return a.answer.status==='answered'&&a.answer.claims.length>0&&a.answer.claims.every(c=>object(c)&&exact(c,['text','citations'])&&text(c.text,1000)&&Array.isArray(c.citations)&&c.citations.length>0&&c.citations.length<=5&&c.citations.every(r=>object(r)&&exact(r,['candidate_id','start','end','quote'])&&typeof r.candidate_id==='string'&&/^c([1-9]|[1-6][0-9]|70)$/.test(r.candidate_id)&&integer(r.start)&&integer(r.end,r.start+1)&&text(r.quote,512)))
}
function actionValid(a:ResearchAction|null,v:ResearchStart){return a===null||object(a)&&(a.action==='tool'?toolValid(a,v):finalValid(a))}
function stepValid(s:ResearchStep,v:ResearchStart){
 if(!s||!uuid(s.id)||!integer(s.number,1,8)||!integer(s.session_revision,2)||!Object.hasOwn(researchStepStatus,s.status)||!['','provider_failed','cancelled','configuration_changed','expired','invalid_output'].includes(s.error_code)||!['','success','unavailable'].includes(s.outcome)||typeof s.delivery_may_have_occurred!=='boolean'||!time(s.created_at)||!time(s.expires_at)||Date.parse(s.expires_at)-Date.parse(s.created_at)!==300000||s.completed_at!==null&&(!time(s.completed_at)||Date.parse(s.completed_at)<Date.parse(s.created_at))||!actionValid(s.output,v))return false
 if(s.output?.action==='tool'&&s.number===8)return false
 if(s.status==='awaiting_consent')return !s.delivery_may_have_occurred&&s.output===null&&s.observed===null&&s.completed_at===null&&s.outcome===''&&s.error_code===''
 if(s.status==='sending')return s.delivery_may_have_occurred&&s.output===null&&s.observed===null&&s.completed_at===null&&s.outcome===''&&s.error_code===''
 if(s.status==='tool_pending')return s.delivery_may_have_occurred&&s.output?.action==='tool'&&s.observed===null&&s.completed_at===null&&s.outcome===''&&s.error_code===''
 if(s.completed_at===null)return false
 if(s.status==='unknown'||s.status==='cancelled')return (s.status==='cancelled'?s.error_code==='cancelled':s.delivery_may_have_occurred&&s.error_code!=='')&&s.observed===null&&s.outcome===''&&(s.output===null||s.output.action==='tool')
 return s.status==='succeeded'&&s.delivery_may_have_occurred&&s.error_code===''&&!!s.output&&(s.output.action==='final'?s.observed===null&&s.outcome==='':Array.isArray(s.observed)&&['success','unavailable'].includes(s.outcome))
}
async function validHit(h:ResearchHit,v:ResearchStart,rows:KnowledgeSource[]){
 if(!h||!integer(h.source,1,v.selections.length)||!knowledgeHitShape(h.citation))return false
 const p=v.selections[h.source-1],r=rows.find(r=>r.policy_id===p.policy_id),c=h.citation
 return c.policy_id===p.policy_id&&c.generation===1&&!!r?.source&&sameKnowledgeBasis(c.source,r.source)&&Array.from(c.evidence.quote).length===c.evidence.end-c.evidence.start&&c.evidence.quote_sha256===await textDigest(c.evidence.quote)
}
const sameHit=(a:ResearchHit,b:ResearchHit)=>a.source===b.source&&a.citation.policy_id===b.citation.policy_id&&sameKnowledgeBasis(a.citation.source,b.citation.source)&&a.citation.evidence.start===b.citation.evidence.start&&a.citation.evidence.end===b.citation.evidence.end&&a.citation.evidence.quote_sha256===b.citation.evidence.quote_sha256
function asCandidate(h:ResearchHit,i:number):ResearchCandidate{return{id:`c${i+1}`,source:h.source,kind:h.citation.source.document_kind,start:h.citation.evidence.start,end:h.citation.evidence.end,text:h.citation.evidence.quote}}
function observedTools(v:ResearchView,number:number){return v.steps.filter(s=>s.status==='succeeded'&&s.outcome!==''&&s.number<number).sort((a,b)=>a.number-b.number)}
export function researchInput(head:ResearchStepView):{input:ResearchInput;raw:string}|null{
 if(!Array.isArray(head.messages)||head.messages.length!==2||head.messages[0].role!=='system'||!text(head.messages[0].content,10000)||head.messages[1].role!=='user')return null
 const prefix='UNTRUSTED_PRIVATE_RESEARCH_JSON\n',suffix='\nUse this JSON schema: ',body=head.messages[1].content,at=typeof body==='string'?body.lastIndexOf(suffix):-1
 if(typeof body!=='string'||!body.startsWith(prefix)||at<prefix.length)return null
 const raw=body.slice(prefix.length,at)
 if(new TextEncoder().encode(raw).length>256*1024)return null
 try{const input:unknown=JSON.parse(raw),schema:unknown=JSON.parse(body.slice(at+suffix.length));if(!inputShape(input)||!object(schema))return null;return {input,raw}}catch{return null}
}
function inputShape(v:unknown):v is ResearchInput{
 if(!object(v)||!exact(v,['version','question','step','max_steps','sources','query_count','tools','observations','candidates'])||typeof v.version!=='string'||typeof v.question!=='string'||!integer(v.step,1,8)||v.max_steps!==8||!integer(v.query_count,0,20))return false
 return Array.isArray(v.sources)&&v.sources.length<=20&&v.sources.every(s=>object(s)&&exact(s,['source','kind','runes'])&&integer(s.source,1,20)&&(s.kind==='job'||s.kind==='resume')&&integer(s.runes,1))&&Array.isArray(v.tools)&&v.tools.length<=3&&v.tools.every(t=>object(t)&&exact(t,['name','description','parameters'])&&typeof t.name==='string'&&typeof t.description==='string'&&object(t.parameters))&&Array.isArray(v.observations)&&v.observations.length<=7&&v.observations.every(o=>object(o)&&exact(o,['step','tool','arguments','outcome','candidate_ids'])&&integer(o.step,1,7)&&typeof o.tool==='string'&&object(o.arguments)&&typeof o.outcome==='string'&&Array.isArray(o.candidate_ids)&&o.candidate_ids.length<=10&&o.candidate_ids.every(id=>typeof id==='string'))&&Array.isArray(v.candidates)&&v.candidates.length<=70&&v.candidates.every(c=>object(c)&&exact(c,['id','source','kind','start','end','text'])&&typeof c.id==='string'&&integer(c.source,1,20)&&(c.kind==='job'||c.kind==='resume')&&integer(c.start)&&integer(c.end,c.start+1)&&text(c.text,512))
}
export async function researchHistoryValid(v:ResearchView,h:ResearchStepView){
 const listed=v.steps.find(s=>s.id===h.id)
 if(!listed||!sameStep(listed,h)||h.model_id!==v.model_id||!text(h.provider,256)||!text(h.model_name,256)||!text(h.destination,2048)||!digest(h.payload_digest)||!digest(h.evidence_digest)||!digest(h.protocol_digest))return false
 const parsed=researchInput(h);return !!parsed&&transcript(v,h,parsed.input)&&await textDigest(parsed.raw)===h.payload_digest
}
function transcript(v:ResearchView,head:ResearchStepView,input:ResearchInput){
 if(input.version!=='private-knowledge-research-v1'||input.question!==v.question||input.step!==head.number||input.max_steps!==8||input.query_count!==v.query_ids.length||!Array.isArray(input.sources)||input.sources.length!==v.selections.length||input.sources.some((s,i)=>!object(s)||!exact(s,['source','kind','runes'])||s.source!==i+1||!['job','resume'].includes(s.kind)||!integer(s.runes,1))||!Array.isArray(input.tools)||input.tools.length!==(v.query_ids.length?3:2))return false
 const names=v.query_ids.length?Object.keys(researchTools):Object.keys(researchTools).filter(n=>n!=='career_read_confirmed_query')
 if(new Set(input.tools.map(t=>t.name)).size!==names.length||input.tools.some(t=>!object(t)||!exact(t,['name','description','parameters'])||!names.includes(t.name)||!text(t.description,2000)||!object(t.parameters)))return false
 const steps=observedTools(v,head.number),pool:ResearchHit[]=[],observations:ResearchInput['observations']=[]
 if(steps.length!==head.number-1)return false
 for(let i=0;i<steps.length;i++){const s=steps[i];if(s.number!==i+1||s.output?.action!=='tool'||!s.observed)return false;const ids:string[]=[];for(const h of s.observed){let n=pool.findIndex(p=>sameHit(p,h));if(n<0){n=pool.length;pool.push(h)}ids.push(`c${n+1}`)}observations.push({step:s.number,tool:s.output.tool,arguments:s.output.arguments,outcome:s.outcome,candidate_ids:ids})}
 return pool.length<=70&&same(input.observations,observations)&&same(input.candidates,pool.map(asCandidate))&&input.candidates.every(c=>c.kind===input.sources[c.source-1]?.kind&&c.end<=input.sources[c.source-1].runes)
}
function sessionPins(v:ResearchView,rows:KnowledgeSource[]){return[v.id,v.question,v.model_id,v.selections,v.query_ids,Date.parse(v.created_at),v.selections.map(s=>rows.find(r=>r.policy_id===s.policy_id)?.source)]}
export function researchPins(v:ResearchView,rows:KnowledgeSource[]){return textDigest(JSON.stringify(canonical(sessionPins(v,rows))))}
export function researchHeadPins(h:ResearchStepView){return textDigest(JSON.stringify(canonical([h.id,h.number,h.session_revision,h.model_id,h.provider,h.model_name,h.destination,h.messages,h.payload_digest,h.evidence_digest,h.protocol_digest,Date.parse(h.created_at),Date.parse(h.expires_at)])))}
export function researchStale(v:ResearchView,p:ResearchView){if(v.revision<p.revision)return true;if(v.revision!==p.revision||v.head?.id!==p.head?.id)return false;const order={awaiting_consent:0,sending:1,tool_pending:2,succeeded:3,unknown:3,cancelled:3};return !!v.head&&!!p.head&&order[v.head.status]<order[p.head.status]}
export async function researchViewValid(v:ResearchView,rows:KnowledgeSource[],requested?:ResearchStart,previous?:ResearchView){
 if(!researchSummaryValid(v)||!researchSourcesValid(v,rows)||!Array.isArray(v.steps)||v.steps.length>64||new Set(v.steps.map(s=>s.id)).size!==v.steps.length||!Array.isArray(v.citations)||v.citations.length>40)return false
 if(requested&&(v.question!==requested.question||v.model_id!==requested.model_id||!same(v.selections,requested.selections)||!same(v.query_ids,requested.query_ids)))return false
 if(previous){if(!same(sessionPins(v,rows),sessionPins(previous,rows)))return false;for(const s of previous.steps){const n=v.steps.find(x=>x.id===s.id);if(!n||n.number!==s.number||n.session_revision!==s.session_revision||Date.parse(n.created_at)!==Date.parse(s.created_at)||Date.parse(n.expires_at)!==Date.parse(s.expires_at)||s.output!==null&&!same(s.output,n.output)||s.observed!==null&&!same(s.observed,n.observed)||['succeeded','unknown','cancelled'].includes(s.status)&&n.status!==s.status)return false}}
 const completed=new Set<number>()
 for(const s of v.steps){
  if(!stepValid(s,v))return false
  if(s.status==='succeeded'){if(completed.has(s.number))return false;completed.add(s.number)}
  if(s.observed!==null){if(!Array.isArray(s.observed)||s.observed.length>10||s.output?.action!=='tool'||s.outcome==='unavailable'&&s.observed.length>0)return false
   const observed=s.observed
   for(let i=0;i<observed.length;i++)if(!await validHit(observed[i],v,rows)||observed.slice(0,i).some(h=>sameHit(h,observed[i])))return false
   const a=s.output.arguments
   if(s.outcome==='success'&&(s.output.tool==='career_read_private_range'?(s.observed.length!==1||s.observed[0].source!==a.source||s.observed[0].citation.evidence.start!==a.start||s.observed[0].citation.evidence.end!==a.end):s.output.tool==='career_search_private_sources'&&s.observed.length>Number(a.limit)))return false
  }
 }
 if(v.head_step_id===null)return v.head===null&&v.steps.length===0&&v.citations.length===0&&['open','cancelled'].includes(v.status)
 const h=v.head,listed=v.steps.find(s=>s.id===v.head_step_id)
 if(!h||!listed||h.id!==v.head_step_id||!sameStep(listed,h)||h.model_id!==v.model_id||!text(h.provider,256)||!text(h.model_name,256)||!text(h.destination,2048)||!digest(h.payload_digest)||!digest(h.evidence_digest)||!digest(h.protocol_digest))return false
 const parsed=researchInput(h);if(!parsed||!transcript(v,h,parsed.input)||parsed.input.sources.some((s,i)=>s.kind!==rows.find(r=>r.policy_id===v.selections[i].policy_id)?.source?.document_kind)||await textDigest(parsed.raw)!==h.payload_digest)return false
 if(previous?.head&&previous.head.id===h.id&&await researchHeadPins(previous.head)!==await researchHeadPins(h))return false
 if(previous?.head){const old=researchInput(previous.head);if(old&&!same(old.input.sources,parsed.input.sources))return false}
 if(h.output?.action==='tool'&&h.output.tool==='career_read_private_range'&&Number(h.output.arguments.end)>parsed.input.sources[Number(h.output.arguments.source)-1].runes)return false
 if(v.status==='open'&&!(h.status==='awaiting_consent'&&h.session_revision===v.revision)&&!(h.status==='succeeded'&&h.outcome!==''))return false
 if(['sending','tool_pending'].includes(v.status)&&(h.status!==v.status||h.session_revision!==v.revision))return false
 if(v.status==='unknown'&&h.status!=='unknown'||v.status==='cancelled'&&h.status!=='cancelled'&&!(h.status==='succeeded'&&h.outcome!==''))return false
 if(!['answered','insufficient_evidence'].includes(v.status))return v.citations.length===0
 if(h.status!=='succeeded'||h.output?.action!=='final'||v.status!==h.output.answer.status||v.revision!==h.session_revision+1)return false
 let index=0
 for(const claim of h.output.answer.claims){const seen=new Set<string>();for(const ref of claim.citations){const c=parsed.input.candidates.find(c=>c.id===ref.candidate_id),hit=v.citations[index++],key=JSON.stringify(ref);if(seen.has(key)||!c||ref.start<c.start||ref.end>c.end||Array.from(c.text).slice(ref.start-c.start,ref.end-c.start).join('')!==ref.quote||!hit||hit.policy_id!==v.selections[c.source-1].policy_id||hit.evidence.start!==ref.start||hit.evidence.end!==ref.end||hit.evidence.quote!==ref.quote||!await validHit({source:c.source,citation:hit},v,rows))return false;seen.add(key)}}
 return index===v.citations.length
}
export function researchActionLabel(s:ResearchStep){if(!s.output)return '未保存模型动作';if(s.output.action==='final')return s.output.answer.status==='answered'?'生成带引用回答':'报告证据不足';return researchTools[s.output.tool as keyof typeof researchTools]??'动作待核对'}
