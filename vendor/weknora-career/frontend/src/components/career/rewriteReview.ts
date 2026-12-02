import {jsonSnapshot} from '../../views/career/state'
import type {CareerScopeGuard} from '../../views/career/scope'
import type {CareerGenerationRun} from '../../types/careerGeneration'
import type {CareerApprovedComposition,CareerProposalStatus} from '../../types/careerProposal'
import type {RewriteReview,RewriteDecision,RewriteTargetContext,ApprovedRewriteText,RewriteApprovalReceipt} from '../../types/careerRewrite'
import type {RewriteClient} from './rewriteGeneration'
import {validRewriteReview,validApprovedText,rewriteStatus,sameJSON} from './rewrite'
export const rewriteReviewState=()=>({view:null as RewriteReview|null,context:null as RewriteTargetContext|null,decisions:[] as RewriteDecision[],busy:false,dirty:false,confirmed:false,needsRefresh:false,historical:false,locked:false,message:'',approved:null as CareerApprovedComposition|null,text:null as ApprovedRewriteText|null,receipt:null as RewriteApprovalReceipt|null})
export function createRewriteReview(s:ReturnType<typeof rewriteReviewState>,client:RewriteClient,scope:CareerScopeGuard,context:(run:CareerGenerationRun,signal:AbortSignal)=>Promise<RewriteTargetContext>,onGone:()=>void=()=>{},makeKey:()=>string=()=>crypto.randomUUID()){
 let epoch=0,run:CareerGenerationRun|null=null,abort=new AbortController()
 const current=(n:number)=>{if(!scope.ensureCurrent()){invalidate(true);return false}return epoch===n}
 function bind(value:CareerGenerationRun){run=jsonSnapshot(value)}
 function invalidate(gone=false){epoch++;abort.abort();abort=new AbortController();const receipt=s.receipt?jsonSnapshot(s.receipt):null;Object.assign(s,rewriteReviewState(),{receipt,locked:gone});if(gone)onGone()}
 function fail(e:unknown,message:string){if([401,403,404].includes(rewriteStatus(e)))invalidate(true);else s.message=message}
 async function load(v:CareerGenerationRun,revision?:number){if(s.busy||s.receipt)return;invalidate();run=jsonSnapshot(v);s.historical=revision!==undefined;const n=epoch;s.busy=true
  try{const [view,ctx]=await Promise.all([client.review(v.id,revision,abort.signal),context(v,abort.signal)]);if(!current(n))return;if(!await validRewriteReview(view,v,ctx)||revision!==undefined&&view.review.revision!==revision)throw Error('invalid rewrite review');if(!current(n))return;s.view=jsonSnapshot(view);s.context=jsonSnapshot(ctx);s.decisions=jsonSnapshot(view.review.decisions)}catch(e){if(current(n))fail(e,'无法核对本次改写的基线、原文引用或服务端最终正文；未采纳建议。')}
  finally{if(current(n))s.busy=false}
 }
 const editable=()=>!!s.view&&!!s.context&&!s.busy&&!s.locked&&!s.historical&&!s.needsRefresh&&!s.receipt&&!s.approved&&!s.view.stale
 function decide(block:string,claim:string,status:CareerProposalStatus){if(!scope.ensureCurrent()||!editable()||!['pending','accepted','rejected'].includes(status))return;const d=s.decisions.find(d=>d.block_id===block&&d.claim_id===claim);if(!d)return;d.status=status;s.dirty=!sameJSON(s.decisions,s.view?.review.decisions);s.confirmed=false}
 async function save(){if(!editable()||!s.dirty||!s.view||!s.context||!run)return;const n=epoch,expected=s.view.review.revision,decisions=jsonSnapshot(s.decisions);s.busy=true;s.confirmed=false;s.message=''
  try{const v=await client.save(run.id,expected,decisions);if(!current(n))return;if(v.review.revision!==expected+1||!sameJSON(v.review.decisions,decisions)||!await validRewriteReview(v,run,s.context))throw Error('rewrite conflict');if(!current(n))return;s.view=jsonSnapshot(v);s.decisions=jsonSnapshot(v.review.decisions);s.dirty=false}
  catch(e){if(current(n)){s.needsRefresh=true;fail(e,'改写选择保存冲突或结果未知，已保留本地选择；请显式读取最新审阅再重新核对，不自动覆盖或批准。')}}finally{if(current(n))s.busy=false}
 }
 const canApprove=()=>editable()&&!s.dirty&&!!s.view&&s.view.review.revision>0&&s.view.can_approve&&s.decisions.every(d=>d.status!=='pending')
 function validVersion(v:CareerApprovedComposition,r:RewriteApprovalReceipt){return v.operation==='rewrite'&&v.run_id===r.runID&&v.review_revision===r.revision&&v.composition_id===r.compositionID&&v.boundary_revision===r.boundaryRevision&&v.rewrite_digest===r.renderedDigest&&sameJSON(v.basis,r.basis)&&sameJSON(v.block_order,s.view?.rendered_blocks.map(b=>b.id))&&(v.base_approved_id??null)===(s.context?.base?.id??null)}
 async function approve(recover=false){if(!scope.ensureCurrent()||s.busy||!run||!s.view||!s.context)return;if(!recover){if(!canApprove()||!s.confirmed)return;s.receipt={runID:run.id,key:makeKey(),revision:s.view.review.revision,compositionID:s.view.composition_id,boundaryRevision:s.view.boundary_revision,renderedDigest:s.view.rendered_digest,basis:jsonSnapshot(s.context.composition.basis)}}
  const r=s.receipt;if(!r)return;const n=epoch;s.busy=true;s.confirmed=false;s.message=''
  try{const version=await client.approve(r.runID,r.revision,r.key);if(!current(n))return;if(!validVersion(version,r))throw Error('wrong rewrite approval');const text=await client.text(version.id,abort.signal);if(!current(n))return;if(!await validApprovedText(text,version,s.context.composition)||!sameJSON(text.blocks,s.view.rendered_blocks))throw Error('wrong approved text');if(!current(n))return;s.approved=jsonSnapshot(version);s.text=jsonSnapshot(text);s.receipt=null}
  catch(e){if(current(n))fail(e,'批准结果未知，可能已生成不可变版本。保留原请求键，禁止编辑或另建批准；仅显式核对原批准请求。')}finally{if(current(n))s.busy=false}
 }
 async function recover(){const receipt=s.receipt;if(!receipt||s.busy||!run||!scope.ensureCurrent())return;if(!s.view||!s.context){const n=epoch;s.busy=true;try{const [view,ctx]=await Promise.all([client.review(receipt.runID,receipt.revision,abort.signal),context(run,abort.signal)]);if(!current(n))return;if(!await validRewriteReview(view,run,ctx)||view.rendered_digest!==receipt.renderedDigest||view.composition_id!==receipt.compositionID||view.boundary_revision!==receipt.boundaryRevision||!sameJSON(ctx.composition.basis,receipt.basis))throw Error('changed approval source');if(!current(n))return;s.view=jsonSnapshot(view);s.context=jsonSnapshot(ctx);s.decisions=jsonSnapshot(view.review.decisions)}catch(e){if(current(n))fail(e,'无法重建原批准修订，未重新提交批准。请保留运行编号核对历史。');return}finally{if(current(n))s.busy=false}}await approve(true)}
 return{bind,load,save,decide,abandon(){if(!s.busy){s.receipt=null;invalidate()}},canApprove,editable,invalidate,approve:()=>approve(false),recover,confirm(value:boolean){s.confirmed=canApprove()&&value}}
}
