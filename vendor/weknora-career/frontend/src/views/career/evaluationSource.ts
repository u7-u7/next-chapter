import type {MemorySummary,MemoryView} from '../../types/careerMemory'
import type {EvaluationMemoryInput} from '../../types/careerEvaluation'
import {jsonSnapshot} from './state'
import type {CareerExtractionRun,CareerExtractionOutput,CareerDocumentVersion,CareerDocumentKind} from '../../types/career'
/** Re-read the selected run before output. The authenticated API remains authoritative. */
export async function readEvaluationFile(kind:CareerDocumentKind,version:CareerDocumentVersion,runId:string,client:{run:(id:string,signal?:AbortSignal)=>Promise<CareerExtractionRun>;output:(id:string,signal?:AbortSignal)=>Promise<CareerExtractionOutput>},signal?:AbortSignal):Promise<string>{
 const run=await client.run(runId,signal)
 if(signal?.aborted)throw new Error('Source read cancelled')
 if(version.source_kind!=='file'||run.document_kind!==kind||run.id!==runId||run.status!=='succeeded'||!run.has_output||run.document_id!==version.document_id||run.version_id!==version.id||run.source_sha256!==version.sha256)throw new Error('Source/run binding mismatch')
 const output=await client.output(run.id,signal)
 if(signal?.aborted)throw new Error('Source read cancelled')
 return output.markdown
}

export function readEvaluationResume(version:CareerDocumentVersion,runId:string,client:Parameters<typeof readEvaluationFile>[3],signal?:AbortSignal){return readEvaluationFile('resume',version,runId,client,signal)}

export function evaluationMemoryEligible(v:MemorySummary):boolean{return !!v&&v.status==='confirmed'&&Number.isSafeInteger(v.revision)&&v.revision>=1&&v.revision<=100&&!!v.source_state&&[v.source_state.changed,v.source_state.match_changed,v.source_state.interview_source_changed,v.source_state.roadmap_changed,v.source_state.checkin_revoked].every(flag=>flag===false)}
/** Read the current canonical whole memory. Catalog storage is not permission
 * for personalization or any provider transmission, so usage_policy is not a gate. */
export async function readEvaluationMemory(row:MemorySummary,client:{get:(id:string,signal?:AbortSignal)=>Promise<MemoryView>},signal?:AbortSignal):Promise<MemoryView>{
 if(!evaluationMemoryEligible(row))throw Error('Memory cannot be selected')
 const value=await client.get(row.id,signal)
 if(signal?.aborted)throw Error('Memory read cancelled')
 if(value.id!==row.id||value.revision!==row.revision||value.confirmed_revision!==value.revision||!evaluationMemoryEligible(value)||typeof value.content!=='string'||!value.content.trim()||Array.from(value.content).length>300)throw Error('Memory revision or source changed')
 return jsonSnapshot(value)
}
export function evaluationMemoryInput(value:MemoryView,id:string=crypto.randomUUID()):EvaluationMemoryInput{return{id,source_kind:'memory',memory_ref:{memory_id:value.id,revision:value.revision}}}
