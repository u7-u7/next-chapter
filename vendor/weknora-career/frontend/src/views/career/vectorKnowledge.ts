import type{KnowledgeSource}from '../../types/careerKnowledge'
import type{EmbeddingCapabilities,EmbeddingIssue,EmbeddingPreview,EmbeddingProgress,EmbeddingRun,VectorQueryIssue,VectorQueryPreview,VectorResult}from '../../types/careerVectors'
import{authorizedKnowledgeSource,knowledgeHitShape,sameKnowledgeBasis,knowledgeStatus}from './knowledgeEvidence'
const integer=(n:number,min=0,max=50000)=>Number.isSafeInteger(n)&&n>=min&&n<=max
export function vectorRequestKey(){return crypto.randomUUID()}
export function embeddingCapabilitiesValid(v:EmbeddingCapabilities){return !!v&&typeof v.available==='boolean'&&typeof v.reason==='string'&&Array.isArray(v.models)&&v.models.every(m=>typeof m.id==='string'&&typeof m.provider==='string'&&typeof m.model_name==='string'&&typeof m.destination==='string'&&integer(m.dimensions,1,4096)&&integer(m.batch_size,1,20))}
export function embeddingPreviewValid(v:EmbeddingPreview,incoming:EmbeddingIssue,rows:KnowledgeSource[]){
 const s=rows.find(s=>s.policy_id===incoming.policy_id&&authorizedKnowledgeSource(s))
 return !!v&&!!s?.source&&v.policy_id===incoming.policy_id&&v.generation===incoming.generation&&v.model_id===incoming.model_id&&v.offset===incoming.offset&&typeof v.id==='string'&&sameKnowledgeBasis(v.source,s.source)&&integer(v.dimensions,1,4096)&&integer(v.total_chunks,1)&&Array.isArray(v.exact_payload)&&v.exact_payload.length>0&&v.exact_payload.length<=20&&v.exact_payload.every((x,i)=>typeof x.text==='string'&&integer(x.start,0,1024*1024)&&x.start%448===0&&integer(x.end,x.start+1,x.start+512)&&Array.from(x.text).length===x.end-x.start&&(i===0||x.start>v.exact_payload[i-1].start))&&typeof v.consumed==='boolean'&&typeof v.prior_delivery_may_have_occurred==='boolean'&&Number.isFinite(Date.parse(v.expires_at))
}
export function embeddingRunValid(v:EmbeddingRun){return !!v&&typeof v.id==='string'&&typeof v.intent_id==='string'&&['sending','succeeded','unknown'].includes(v.status)&&typeof v.error_code==='string'&&v.delivery_may_have_occurred===true&&integer(v.indexed_chunks)&&integer(v.total_chunks,1)&&v.indexed_chunks<=v.total_chunks&&v.source_complete===(v.indexed_chunks===v.total_chunks)}
export function embeddingProgressValid(v:EmbeddingProgress,policy:string,model:string){return !!v&&typeof v.available==='boolean'&&v.policy_id===policy&&v.model_id===model&&integer(v.batch_size,1,20)&&integer(v.indexed_chunks)&&integer(v.total_chunks,1)&&v.indexed_chunks<=v.total_chunks&&(v.next_offset===null||integer(v.next_offset,0,v.total_chunks-1))&&Array.isArray(v.runs)&&v.runs.length<=20&&v.runs.every(embeddingRunValid)}
export function queryPreviewValid(v:VectorQueryPreview,requested:VectorQueryIssue,rows:KnowledgeSource[]){
 if(!v||typeof v.id!=='string'||v.model_id!==requested.model_id||v.query!==requested.query||v.mode!==requested.mode||v.top_k!==requested.top_k||!Array.isArray(v.selections)||v.selections.length!==requested.selections.length||!Array.isArray(v.sources)||v.sources.length!==v.selections.length||!['awaiting_consent','sending','succeeded','unknown'].includes(v.status)||!integer(v.dimensions,1,4096)||!Number.isFinite(Date.parse(v.expires_at)))return false
 const seen=new Set<string>()
 return v.selections.every((x,i)=>{const s=rows.find(s=>s.policy_id===x.policy_id&&authorizedKnowledgeSource(s));if(seen.has(x.policy_id))return false;seen.add(x.policy_id);return x.generation===1&&requested.selections.some(y=>y.policy_id===x.policy_id&&y.generation===x.generation)&&!!s?.source&&sameKnowledgeBasis(v.sources[i],s.source)})
}
export function vectorResultValid(v:VectorResult,preview:VectorQueryPreview,rows:KnowledgeSource[]){
 if(!v||!queryPreviewValid(v.query,preview,rows)||v.query.id!==preview.id||typeof v.available!=='boolean'||typeof v.reason!=='string'||v.candidate_limit!==20||!Array.isArray(v.hits)||v.hits.length>preview.top_k)return false
 if(!v.available)return v.hits.length===0
 if(v.query.status!=='succeeded'||v.ranking!==(preview.mode==='hybrid'?'hybrid_rrf_60_v1':'vector_cosine_v1'))return false
 const seen=new Set<string>()
 return v.hits.every(h=>{
  const c=h.citation,key=`${c?.policy_id}:${c?.evidence?.start}:${c?.evidence?.end}`,i=preview.selections.findIndex(s=>s.policy_id===c?.policy_id)
  if(!knowledgeHitShape(c)||i<0||seen.has(key)||!sameKnowledgeBasis(c.source,preview.sources[i]))return false;seen.add(key)
  if(h.vector_rank!==null&&(!integer(h.vector_rank,1,20)||h.cosine_similarity===null||!Number.isFinite(h.cosine_similarity)||h.cosine_similarity< -1||h.cosine_similarity>1))return false
  if(h.keyword_rank!==null&&(!integer(h.keyword_rank,1,20)||h.keyword_score===null||!Number.isFinite(h.keyword_score)))return false
  if(preview.mode==='vector')return h.vector_rank!==null&&h.keyword_rank===null&&c.score===h.cosine_similarity
  const score=(h.vector_rank===null?0:1/(60+h.vector_rank))+(h.keyword_rank===null?0:1/(60+h.keyword_rank))
  return score>0&&Math.abs(c.score-score)<1e-12
 })
}
export function vectorKnowledgeError(e:unknown){const s=knowledgeStatus(e);if(s===409)return '来源向量尚未完整、模型 / 密钥已变化、额度不足或该批次已有记录。请读取最新状态并重新核对；不自动重发。';if(s===503||s===404)return '向量接口、模型或所选来源当前不可用。请读取最新状态；原关键词检索不受此面板控制。';if(s===422||s===400)return '请核对来源、模型、查询与片段位置；不接受自定义原文、向量或接收方。';return '结果尚未确认。保留原意向并读取服务器状态，不自动发送或重试。'}
