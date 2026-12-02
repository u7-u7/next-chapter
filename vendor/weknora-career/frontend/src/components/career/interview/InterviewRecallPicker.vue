<script setup lang="ts">
import { computed, onUnmounted, onMounted, ref, watch } from 'vue'
import CareerMemoryRecall from '../CareerMemoryRecall.vue'
import type { CareerScopeGuard } from '../../../views/career/scope'
import type {MemoryUsagePolicy} from '../../../types/careerMemory'
import type { InterviewMemorySelection } from '../../../types/careerMemoryContext'
import { recallPin, freshRecallPins, type InterviewRecallChoice, type InterviewRecallPin } from './recallPicker'
const props=defineProps<{scope:CareerScopeGuard;disabled?:boolean;accessLocked?:boolean;sessionKey:string;excludedMemoryIds?:string[];maxSelections?:number}>()
const emit=defineEmits<{change:[InterviewMemorySelection[]];blocking:[boolean];privateGone:[];fresh:[boolean];policies:[Record<string,MemoryUsagePolicy>]}>()
const pins=ref<InterviewRecallPin[]>([]),error=ref(''),now=ref(Date.now()),queryBlocking=ref(false)
const fresh=computed(()=>freshRecallPins(pins.value,now.value))
function publish(){emit('change',pins.value.map(v=>({...v.selection,recall:{...v.selection.recall}})));emit('policies',Object.fromEntries(pins.value.map(v=>[v.selection.memory_id,{purposes:[...v.usagePolicy.purposes],use_until:v.usagePolicy.use_until}]))) }
function clear(){pins.value=[];error.value='';publish()}
function choose(value:InterviewRecallChoice){if(props.disabled||props.accessLocked||queryBlocking.value||!props.scope.ensureCurrent())return;const pin=recallPin(value,props.excludedMemoryIds??[],pins.value,props.maxSelections??5);if(!pin){error.value='该候选已到期、重复或超过合计 5 条限制。请核对当前会话、手动选择和新查询结果。';return}pins.value=[...pins.value,pin];error.value='';publish()}
function remove(id:string){if(props.disabled||queryBlocking.value)return;pins.value=pins.value.filter(v=>v.selection.memory_id!==id);publish()}
watch(fresh,value=>emit('fresh',value),{immediate:true,flush:'sync'})
watch(()=>props.sessionKey,clear,{flush:'sync'})
watch(()=>props.accessLocked,value=>{if(value)clear()},{flush:'sync'})
let clock:ReturnType<typeof setInterval>|undefined
onMounted(()=>{clock=setInterval(()=>{now.value=Date.now()},1000)})
onUnmounted(()=>{if(clock)clearInterval(clock);clear();emit('blocking',false)})
</script>
<template><section aria-label="面试独立召回选择"><h3>从独立召回结果选择本次面试上下文</h3>
<p>查询同意与模型发送同意分开。先在下面单独核对并同意查询，再点击候选的“选择给本次面试预览”；不会自动选中或直接发送给模型。手动和召回合计最多 5 条，不能重复同一记忆。</p>
<p>查询结果有效期只限制新的选择 / 新的模型预览。已创建的模型发送预览有自己的独立同意和期限；删除查询或查询到期不会撤回它。投影撤销、到期或来源变化仍会阻止后续确认与使用。已发送内容无法撤回，失效的历史依赖可能需要新建会话。</p>
<p v-if="error" role="alert">{{ error }}</p><p v-if="!fresh&&pins.length" role="alert">所选查询或投影已到期，不能创建新模型预览。已有冻结预览仍按其独立期限和投影授权核验；需要新预览时请移除并重新查询选择。</p>
<ul><li v-for="pin in pins" :key="pin.selection.memory_id">已选记忆 {{ pin.selection.memory_id }} · 修订 {{ pin.selection.expected_revision }} · 查询 {{ pin.selection.recall?.query_id }} · 投影 {{ pin.selection.recall?.projection_id }} · 授权至 {{ pin.useUntil }} <button :disabled="disabled||queryBlocking" @click="remove(pin.selection.memory_id)">移除此召回选择（不改远端授权）</button></li></ul>
<CareerMemoryRecall :key="sessionKey" :scope="scope" :disabled="!!disabled" :scope-changed="false" :access-lost="!!accessLocked" :selection-disabled="pins.length>=(maxSelections??5)" :excluded-memory-ids="[...(excludedMemoryIds??[]),...pins.map(v=>v.selection.memory_id)]" fixed-purpose="interview_practice" interview-selection @choose="choose" @blocking="queryBlocking=$event;emit('blocking',$event)" @private-gone="clear();emit('privateGone')"/>
</section></template>
