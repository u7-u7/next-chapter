<script setup lang="ts">
import {jsonSnapshot} from '../../views/career/state'
import {onMounted,onBeforeUnmount,reactive,watch} from 'vue'
import type {CareerScopeGuard} from '../../views/career/scope'
import type {CareerGenerationRun} from '../../types/careerGeneration'
import type {CareerProposalStatus} from '../../types/careerProposal'
import type {RewriteApprovalReceipt} from '../../types/careerRewrite'
import {careerRewriteClient} from '../../api/careerRewrite'
import {readRewriteContext} from './rewriteSource'
import {rewriteReviewState,createRewriteReview} from './rewriteReview'
import CareerApprovedExport from './CareerApprovedExport.vue'
const props=defineProps<{scope:CareerScopeGuard;scopeKey:string;run:CareerGenerationRun;revision?:number;recovery?:RewriteApprovalReceipt|null}>()
const emit=defineEmits<{blocking:[boolean];dirty:[boolean];receipt:[RewriteApprovalReceipt|null];sourceUnavailable:[number]}>()
const state=reactive(rewriteReviewState()),client=careerRewriteClient(props.scope),control=createRewriteReview(state,client,props.scope,(run,signal)=>readRewriteContext(props.scope,run,client,signal),()=>emit('sourceUnavailable',403))
function original(id:string){return state.context?.composition.groups.flatMap(g=>g.members).find(c=>c.id===id)}
function choose(block:string,claim:string,event:Event){control.decide(block,claim,(event.target as HTMLSelectElement).value as CareerProposalStatus)}
async function refresh(){if(state.dirty&&!window.confirm('刷新会放弃当前未保存选择，按服务端最新修订重新核对。继续？'))return;await control.load(props.run,props.revision)}
watch(()=>state.busy||!!state.receipt,v=>emit('blocking',v),{flush:'sync'})
watch(()=>state.dirty,v=>emit('dirty',v),{flush:'sync'})
watch(()=>state.receipt,v=>emit('receipt',v?jsonSnapshot(v):null),{deep:true,flush:'sync'})
watch(()=>[props.run.id,props.scopeKey,props.scope,props.revision],()=>{control.invalidate();control.bind(props.run);void refresh()},{flush:'sync'})
onMounted(()=>{control.bind(props.run);if(props.recovery?.runID===props.run.id)state.receipt=jsonSnapshot(props.recovery);else void refresh()})
onBeforeUnmount(()=>{control.invalidate();emit('blocking',false);emit('dirty',false)})
</script>
<template><section class="rewrite-review" aria-label="逐项文字改写审阅"><h3>逐项文字改写审阅（建议语义未核实）</h3><p>此稿仅覆盖本次编排的确认块，不代表完整简历。引用只证明这些文字出现在已提供单位中，不证明语义等价、责任归属、资格或结果真实。请特别核对公司、角色、日期、数字、否定和遗漏。手工确认或已批准的模型文字不是原件事实。</p>
<p v-if="state.message" role="alert">{{ state.message }}</p><p v-if="state.busy" role="status">正在核对 / 保存改写审阅…</p><button :disabled="state.busy||!!state.receipt" @click="refresh">只读刷新改写审阅（重新核对）</button>
<article v-if="state.receipt" role="alert"><p>原批准运行 {{ state.receipt.runID }} · 审阅 r{{ state.receipt.revision }}，批准结果未确认。保留原请求键，不能编辑或另建批准版本；私人正文失效时仅保留此恢复标识。</p><button :disabled="state.busy" @click="control.recover">显式核对原改写批准（原请求键）</button><button :disabled="state.busy" @click="control.abandon()">明确结束本地批准恢复（可能已保存，不改服务器）</button></article>
<template v-if="state.view"><p>编排 {{ state.view.composition_id }} · 边界 r{{ state.view.boundary_revision }} · 改写审阅 r{{ state.view.review.revision }}{{ state.historical?'（历史只读）':'' }}</p><p v-if="state.view.stale" role="alert">来源或边界已变化，本轮不能批准；不自动迁移到新资料。</p><p v-if="state.dirty">下方完整最终稿仍是上次保存选择的版本。先保存本次选择，再重新核对完整正文。</p>
<article v-for="suggestion in state.view.rewrite_suggestions" :key="suggestion.block_id+'/'+suggestion.claim_id"><h4>块 {{ suggestion.block_id }} · 条目 {{ suggestion.claim_id }}</h4><div class="rewrite-compare"><section><h5>原始确认材料（{{ original(suggestion.claim_id)?.origin==='source_literal'?'原文表述':'用户提供 / 确认文字' }}）</h5><pre>{{ original(suggestion.claim_id)?.value }}</pre><h5>本轮采用的明确基线</h5><pre>{{ suggestion.before_text }}</pre><p>正文摘要 {{ suggestion.before_sha256 }}</p></section><section><h5>模型改写建议（未核实）</h5><pre>{{ suggestion.proposed_text }}</pre><p>接受仅决定采用这段文字，不改变原始条目、来源或事实状态。</p></section></div>
<section class="rewrite-reason"><h5>模型提供的改写理由（未核实）</h5><pre v-if="suggestion.reason!==undefined">{{ suggestion.reason }}</pre><p v-else>此历史建议未提供改写理由；不推断或补造解释。</p><p>理由是模型对措辞修改的解释，不是事实或语义支持性验证。</p></section>
<details><summary>逐字引用位置与来源分类（不作语义证明）</summary><section v-for="unit in suggestion.source_units" :key="unit.id"><p>{{ unit.kind==='original_quote'?'原件提取引文':unit.kind==='user_confirmed_text'?'用户确认表述（非原件事实）':'已批准模型文字（非原件事实）' }} · 条目 {{ unit.claim_id }}</p><pre>{{ unit.text }}</pre><template v-if="unit.original_evidence"><p>原件字符 {{ unit.original_evidence.start }}–{{ unit.original_evidence.end }} · {{ unit.original_evidence.coverage }} · {{ unit.original_evidence.quote_sha256 }}</p><pre>{{ JSON.stringify(unit.original_evidence.locators,null,2) }}</pre></template></section><section v-for="(link,index) in suggestion.evidence_links" :key="index"><p>建议字符 {{ link.start }}–{{ link.end }}：{{ Array.from(suggestion.proposed_text).slice(link.start,link.end).join('') }}</p><ul><li v-for="(ref,n) in link.references" :key="n">来源单位 {{ ref.unit_id }} · 字符 {{ ref.start }}–{{ ref.end }}<pre>{{ ref.quote }}</pre></li></ul></section></details>
<label>本项决定<select :value="state.decisions.find(d=>d.block_id===suggestion.block_id&&d.claim_id===suggestion.claim_id)?.status" :disabled="!control.editable()" @change="choose(suggestion.block_id,suggestion.claim_id,$event)"><option value="pending">待决定 / 撤回本次选择</option><option value="accepted">接受这项文字建议（非事实验证）</option><option value="rejected">拒绝建议，保留基线文字</option></select></label></article>
<button :disabled="!control.editable()||!state.dirty" @click="control.save">保存逐项决定并重建完整最终稿</button>
<section aria-label="服务端完整改写最终稿"><h4>已保存决定对应的完整最终正文</h4><article v-for="block in state.view.rendered_blocks" :key="block.id"><h5>块 {{ block.id }}</h5><section v-for="member in block.members" :key="member.claim_id"><p>{{ member.claim_id }} · {{ member.origin==='user_accepted_model'?'用户采用的模型文字，未核实':member.origin==='manual'?'手工确认表述，非原件事实':'原文表述' }}</p><pre>{{ member.text }}</pre></section></article><p>最终正文摘要 {{ state.view.rendered_digest }}</p></section>
<label><input type="checkbox" :checked="state.confirmed" :disabled="!control.canApprove()" @change="control.confirm(($event.target as HTMLInputElement).checked)"/>我已核对保存后的完整最终正文，单独同意保存此改写稿版本；不把接受当作资格或事实验证。</label><button :disabled="!control.canApprove()||!state.confirmed" @click="control.approve">保存已批准文字改写稿</button>
<p>批准前可改回“待决定”或拒绝建议，再保存新审阅。批准后旧版本不可变；需要撤销采用时，重新读取本轮审阅、保留基线文字并另存新版本，不能撤回已下载副本。</p>
</template>
<article v-if="state.approved&&state.text"><h4>已批准改写稿 {{ state.approved.id }}</h4><p>运行 {{ state.approved.run_id }} · 审阅 r{{ state.approved.review_revision }} · 边界 r{{ state.approved.boundary_revision }} · 基线 {{ state.approved.base_approved_id??'原始材料' }} · {{ state.approved.rewrite_digest }}</p><p>预览正文已与批准快照核对一致。下载不会再次调用模型。</p><CareerApprovedExport operation="rewrite" :approved-id="state.approved.id" :scope="scope" :scope-key="scopeKey" @source-unavailable="emit('sourceUnavailable',$event)"/><button :disabled="state.busy" @click="refresh">重新读取审阅以准备另一个版本（旧版保留）</button></article>
</section></template>
<style scoped>.rewrite-review{border:1px solid var(--c-line);border-radius:var(--app-radius-md);padding:var(--app-space-4);margin-block:var(--app-space-4)}article{border-top:1px solid var(--c-line);padding-block:var(--app-space-3)}.rewrite-compare{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:var(--app-space-4)}pre{white-space:pre-wrap;overflow-wrap:anywhere}p{overflow-wrap:anywhere}label{display:block;margin-block:var(--app-space-3)}@media(max-width:760px){.rewrite-compare{grid-template-columns:1fr}}</style>
