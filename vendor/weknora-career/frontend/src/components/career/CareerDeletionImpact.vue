<script setup lang="ts">
import {reactive,ref,watch,onUnmounted} from 'vue'
import {careerDeletionClient} from '../../api/careerDeletion'
import type {CareerScopeGuard} from '../../views/career/scope'
import type {DeletionTarget,DeletionResult} from '../../types/careerMemoryContext'
import {deletionState,deletionController,deletionCountLabels as countLabels,deletionKindLabels as kindLabels,deletionActionLabels as actionLabels} from '../../views/career/deletionImpact'
const props=defineProps<{scope:CareerScopeGuard;scopeChanged?:boolean;accessLost?:boolean}>()
const emit=defineEmits<{privateGone:[];blocking:[boolean]}>()
const state=reactive(deletionState()),opened=ref(false)
let resolve:((result:DeletionResult|null)=>void)|undefined
const control=deletionController(state,careerDeletionClient(props.scope),props.scope.assertCurrent,()=>emit('privateGone'))
function finish(result:DeletionResult|null){opened.value=false;resolve?.(result);resolve=undefined;emit('blocking',false)}
async function request(target:DeletionTarget):Promise<DeletionResult|null>{if(opened.value)return null;opened.value=true;emit('blocking',true);const result=new Promise<DeletionResult|null>(done=>{resolve=done});await control.preview(target);return result}
async function apply(recover=false){await control.apply(recover);if(state.result)finish(state.result)}
function close(){if(state.busy||state.pending||state.opaque)return;control.clear();finish(null)}
function abandon(){if(state.busy||!window.confirm('当前请求可能已删除成功；放弃本地恢复键不会撤销服务器操作。请先核对记录。确认结束本地核对？'))return;control.clear();finish(null)}
watch(()=>props.scopeChanged,value=>{if(value){control.clear();finish(null)}},{flush:'sync'})
watch(()=>props.accessLost,value=>{if(value&&opened.value)control.privateLost(false)},{flush:'sync'})
onUnmounted(()=>{control.dispose();finish(null)})
defineExpose({request})
</script>
<template><section v-if="opened" class="career-card" role="region" aria-label="删除影响确认"><h2>本次删除 / 拒绝的完整影响</h2><p>先读取服务端依赖图，不会立即删除。包含整段受影响面试会话，可能包括早期尚未使用记忆的问题。发送同意不代替本次删除同意。</p><p v-if="state.busy" role="status">核对中…</p><p v-if="state.error" role="alert">{{ state.error }}</p>
<template v-if="state.preview"><p>目标 {{ state.preview.target.kind }} · {{ state.preview.target.id }} · 修订 {{ state.preview.target.expected_revision }} · {{ state.preview.target.operation }}；有效至 {{ state.preview.expires_at }}</p><dl><template v-for="(count,name) in state.preview.counts" :key="name"><dt>{{ countLabels[name] || name }}</dt><dd>{{ count }}</dd></template></dl><ul><li v-for="item in state.preview.items" :key="`${item.kind}/${item.id}`">{{ kindLabels[item.kind]||item.kind }} · {{ item.id }} · 修订 {{ item.revision }} · 创建 {{ item.created_at }} · {{ actionLabels[item.action] || item.action }} <strong v-if="item.delivery_may_have_occurred">可能已向外部发送，无法撤回</strong></li></ul><p>本地删除不会让远端模型忘记，不能撤回未知发送、费用、下载副本、备份或 WAL。未发布运行不等于本地已有问答。</p><label><input type="checkbox" :checked="state.approved" :disabled="state.busy||!!state.pending" @change="control.approve(($event.target as HTMLInputElement).checked)"/>我已核对本次全部对象和完整会话范围，明确同意此次级联删除 / 拒绝。</label><button :disabled="state.busy||!state.approved||!!state.pending" @click="apply()">按本次预览确认执行</button></template>
<p v-if="state.pending">结果未知，保留原预览、digest 与同一幂等键；过期也不会新建请求。恢复只重放原请求，可能取得既有成功回执。</p><button v-if="state.pending" :disabled="state.busy||state.locked" @click="apply(true)">明确恢复原删除请求</button><p v-if="state.opaque">权限失效后仅保留原请求 {{ state.opaque.id }} 标识；私人图与 digest 已清除。没有安全 receipt-only 接口，不重建请求。重新核对当前记录不能证明旧请求未执行。</p><button v-if="state.target&&!state.preview&&!state.pending&&!state.locked" :disabled="state.busy" @click="control.preview(state.target)">重新获取影响预览（重新勾选）</button><button v-if="state.pending||state.opaque" :disabled="state.busy" @click="abandon">已核对，结束本地未知请求恢复</button><button v-else :disabled="state.busy" @click="close">关闭（不执行删除）</button></section></template>
