import {getCareerComposition} from '../../api/career'
import type {CareerScopeGuard} from '../../views/career/scope'
import type {CareerGenerationRun} from '../../types/careerGeneration'
import type {CareerComposition} from '../../types/career'
import {loadMatchSource} from '../../views/career/matchSource'
import {validateComposition} from '../../views/career/composition'
import {requireSuccess} from '../../views/career/state'
import type {RewriteClient} from './rewriteGeneration'
import {validApprovedBase,validApprovedText} from './rewrite'
export async function readRewriteBase(client:RewriteClient,c:CareerComposition,id:string,signal?:AbortSignal){
 for(let offset=0;offset<=10000;offset+=20){const page=await client.versions(c.id,offset,'all',signal);if(!page.success||!Array.isArray(page.data)||page.data.length>20||!Number.isInteger(page.total))throw Error('invalid base list');const item=page.data.find(v=>v.id===id);if(item){const version=await client.version(id,item.operation??'',signal);if(!validApprovedBase(version,c))throw Error('incompatible approved base');const text=version.operation==='rewrite'?await client.text(id,signal):null;if(text&&!await validApprovedText(text,version,c))throw Error('invalid approved base text');return{base:version,baseText:text}}if(offset+page.data.length>=page.total||!page.data.length)break}
 throw Error('approved base not found')
}
export async function readRewriteContext(scope:CareerScopeGuard,run:CareerGenerationRun,client:RewriteClient,signal:AbortSignal){
 if(run.operation!=='rewrite')throw Error('wrong operation')
 const composition=requireSuccess(await getCareerComposition(scope,run.composition_id,run.boundary_revision,signal)).data
 const [resume,job]=await Promise.all([loadMatchSource(scope,'resume',composition.basis.resume.structure_id,composition.basis.resume.revision,signal),loadMatchSource(scope,'job',composition.basis.job.structure_id,composition.basis.job.revision,signal)])
 if(!validateComposition(composition,resume,job))throw Error('invalid pinned rewrite sources')
 const base=run.base_approved_id?await readRewriteBase(client,composition,run.base_approved_id,signal):{base:null,baseText:null}
 scope.assertCurrent();return{composition,resumeText:resume.text,requirements:job.structure.claims,targetIDs:[...(run.rewrite_target_ids??[])],modelID:run.model_id,...base,...(run.include_rewrite_reason?{includeRewriteReason:true}:{})}
}
