import type {CareerDocumentKind} from '../../types/career'
import type {KnowledgeHit,KnowledgeOriginal,KnowledgeSource,KnowledgePublish} from '../../types/careerKnowledge'
import type {CareerScopeGuard} from './scope'
import * as api from '../../api/career'
import {requireSuccess,careerError} from './state'
import {textDigest} from './structure'
import {runMatchesSource,validateExtractionOutput} from './extraction'
import {citationSourceMatches,knowledgeStatus} from './knowledgeEvidence'
export {authorizedKnowledgeSource,searchableSource,knowledgeStatus,knowledgeHitShape,sameKnowledgeBasis,citationSourceMatches} from './knowledgeEvidence'

export function knowledgeError(error:unknown){
 const status=knowledgeStatus(error)
 if(status===503)return '私有检索暂不可用，请稍后刷新。清理中的来源须等待后台验证完成。'
 if(status===422||status===400)return '请选择有效来源并核对输入；查询最多 4096 字节，最多选择 20 份来源。'
 if(status===409)return '来源、授权或容量发生变化，请刷新核对；不会覆盖已有版本。'
 return careerError(error)
}
export const knowledgeIndexLabels:Record<string,string>={published:'已发布',not_published:'尚未发布',unavailable:'需要重新核对',cleanup_pending:'清理待验证',pending:'清理待验证',never_published:'从未发布，已撤销',verified_online:'在线清理已验证'}
export function knowledgePublish(v:KnowledgeOriginal,key=crypto.randomUUID()):KnowledgePublish{return {document_kind:v.kind,document_id:v.documentId,version_id:v.version.id,...(v.runId?{extraction_run_id:v.runId}:{}),explicit_confirm:true,idempotency_key:key}}
export async function loadKnowledgeOriginal(scope:CareerScopeGuard,kind:CareerDocumentKind,documentId:string,versionId:string,runId:string|null,signal?:AbortSignal,client=api):Promise<KnowledgeOriginal>{
 scope.assertCurrent()
 const detail=requireSuccess(await client.getCareerDocument(scope,kind,documentId,signal)).data
 const version=detail.versions.find(v=>v.id===versionId)
 if(detail.document.id!==documentId||detail.document.kind!==kind||!version||version.document_id!==documentId)throw {status:404}
 let text:string,parserVersion:string|null=null
 if(kind==='job'&&version.source_kind==='manual'){
  if(runId!==null||version.extracted_text===null)throw {status:404};text=version.extracted_text
 }else{
  if(version.source_kind!=='file'||!runId)throw {status:404}
  const run=requireSuccess(await client.getCareerExtraction(scope,runId,signal)).data
  if(run.id!==runId||!runMatchesSource(run,documentId,version,kind)||run.status!=='succeeded'||!run.has_output)throw {status:404}
  const out=requireSuccess(await client.getCareerExtractionOutput(scope,runId,signal)).data
  if(!validateExtractionOutput(out,version.sha256))throw {status:404};text=out.markdown;parserVersion=run.parser_version
 }
 const textSha256=await textDigest(text)
 if(new TextEncoder().encode(text).length>1024*1024)throw {status:422}
 scope.assertCurrent();return {kind,documentId,version,runId,parserVersion,text,textSha256}
}
export async function validateKnowledgeHit(hit:KnowledgeHit,source:KnowledgeSource,original:KnowledgeOriginal){
 if(!citationSourceMatches(hit,source)||!Number.isFinite(hit.score))return false
 const b=hit.source,e=hit.evidence,runes=Array.from(original.text)
 if(b.document_kind!==original.kind||b.document_id!==original.documentId||b.version_id!==original.version.id||b.source_sha256!==original.version.sha256||b.text_sha256!==original.textSha256||b.extraction_run_id!==original.runId||b.parser_version!==original.parserVersion)return false
 if(!Number.isSafeInteger(e.start)||!Number.isSafeInteger(e.end)||e.start<0||e.end<=e.start||e.end>runes.length||e.end-e.start>512||runes.slice(e.start,e.end).join('')!==e.quote||await textDigest(e.quote)!==e.quote_sha256)return false
 return ['full','partial','unknown'].includes(e.coverage)&&Array.isArray(e.locators)&&e.locators.every(l=>l.source_hash===b.source_sha256)
}
