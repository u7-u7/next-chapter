<script setup lang="ts">
import {computed,onMounted,onUnmounted,reactive,watch} from 'vue'
import type {CareerScopeGuard} from './scope'
import type {RoadmapView} from '../../types/careerRoadmap'
import {careerRoadmapResourceClient} from '../../api/careerRoadmapResource'
import {roadmapResourceController,roadmapResourceState,resourceStatusLabels} from './roadmapResource'
const props=defineProps<{scope:CareerScopeGuard;roadmap:RoadmapView;disabled?:boolean;accessLost?:boolean}>()
const emit=defineEmits<{busy:[boolean];blocking:[boolean];privateGone:[]}>()
const state=reactive(roadmapResourceState()),control=roadmapResourceController(state,props.scope,careerRoadmapResourceClient(props.scope),()=>emit('privateGone'))
const selected=computed(()=>state.choices.find(v=>v.key===state.selected))
const unavailable=computed(()=>props.disabled||props.accessLost||state.locked||state.loading||state.busy||!state.capabilities?.available)
const signature=computed(()=>JSON.stringify([props.roadmap.id,props.roadmap.revision,props.roadmap.tasks.map(t=>[t.id,t.title,t.resources]),props.roadmap.generation_seed?.resources]))
function start(){if(props.accessLost){control.privateLost();return}void control.start(props.roadmap,!props.disabled)}
function choose(key:string){if(props.disabled||props.accessLost||state.locked)return;control.choose(key)}
function refresh(){if(props.disabled||props.accessLost||state.locked)return;void control.refresh()}
function check(){if(props.disabled||props.accessLost||state.locked)return;void control.check()}
watch(signature,start,{flush:'sync'})
watch(()=>props.scope,()=>control.privateLost(),{flush:'sync'})
watch(()=>props.disabled,value=>{if(value)control.pause()},{flush:'sync'})
watch(()=>props.accessLost,value=>{if(value)control.privateLost()},{flush:'sync'})
watch(()=>state.busy,value=>{emit('busy',value);emit('blocking',value)},{flush:'sync'})
onMounted(start)
onUnmounted(()=>{control.clear();emit('busy',false);emit('blocking',false)})
</script>
<template>
 <section class="resource-check-panel" aria-label="即时地址核验">
  <h3>即时地址核验（不保存结果）</h3>
  <p>只检查此刻地址可达性，不代表内容质量、相关性、安全性或无需登录。原资源仍是用户提供、未验证；核验不会修改计划或网址，也不向资源网站发送简历 / JD 正文。</p>
  <p v-if="state.error" role="alert">{{ state.error }}</p><p v-if="state.message" role="status">{{ state.message }}</p>
  <p v-if="state.locked||accessLost">私人访问已失效，已清除资源地址、结果和同意。</p>
  <template v-else>
   <button type="button" :disabled="disabled||state.loading||state.busy" @click="refresh">只读核对资源核验能力（不访问资源）</button>
   <p v-if="state.loading" role="status">读取当前计划修订的核验能力…</p>
   <p v-if="!state.capabilities?.available">当前部署未开放即时地址核验，或尚未取得当前能力；不会自动访问网站。</p>
   <p v-if="!state.choices.length">当前保存的修订没有可选择的任务资源或初始固定资源。请先明确保存资源，草稿地址不会直接送去核验。</p>
   <label v-else>选择一项已保存资源<select :value="state.selected" :disabled="disabled||state.busy" @change="choose(($event.target as HTMLSelectElement).value)"><option value="">请选择（不自动核验）</option><option v-for="item in state.choices" :key="item.key" :value="item.key">{{ item.label }} · {{ item.resource.title }} · {{ item.resource.url }}</option></select></label>
   <article v-if="selected" aria-label="本次资源核验目标">
    <p>{{ selected.label }}</p><p class="literal">资源标题：{{ selected.resource.title }}</p><p class="literal">原网址：{{ selected.resource.url }}</p>
    <p>固定计划修订 {{ state.revision }}；网站访问总时限最多 8 秒，最多跟随 3 次 HTTPS 跳转。再次主动核验会重新访问该地址。</p>
    <label><input v-model="state.approved" type="checkbox" :disabled="unavailable"/>我明确同意核验服务只访问此 URL 及最多 3 次 HTTPS 跳转；访问站点时不发送简历 / JD 正文、Cookie 或凭据。</label>
    <button type="button" :disabled="unavailable||!state.approved" @click="check">核验选中资源一次</button>
   </article>
   <p v-if="state.busy" role="status">地址核验进行中；不会自动重试或访问下一项资源。</p>
   <button v-if="state.busy" type="button" @click="control.pause()">停止本页核验（不能撤回网站访问）</button>
   <p v-if="state.unknown" role="alert">未确认检查结果；站点可能已收到访问。再次勾选并核验会重新访问该地址。</p>
   <article v-if="state.result" aria-label="本次地址核验结果"><h4>{{ resourceStatusLabels[state.result.status] }}</h4><dl><dt>检查时间（服务端记录）</dt><dd>{{ state.result.checked_at }}</dd><dt>请求方法</dt><dd>{{ state.result.method==='none'?'尚未发出 HTTP 请求':state.result.method }}</dd><dt v-if="state.result.http_status!==undefined">HTTP 状态码</dt><dd v-if="state.result.http_status!==undefined">{{ state.result.http_status }}</dd><dt>跳转次数</dt><dd>{{ state.result.redirect_count }}</dd><dt v-if="state.result.final_origin">实际访问的站点（不含路径）</dt><dd v-if="state.result.final_origin" class="literal">{{ state.result.final_origin }}</dd></dl><p>仅为检查时的可达性事实；不评价内容质量、学习效果、相关性、许可或是否需要登录。结果仅保留本页，刷新、切换资源 / 计划修订或身份变化即清除。原资源标记仍为“用户提供，未验证”。</p></article>
  </template>
 </section>
</template>
<style scoped>
.resource-check-panel{border:1px solid var(--c-line);border-radius:var(--app-radius-md);padding:var(--app-space-4);margin-block:var(--app-space-4);min-width:0;color:var(--c-text)}
label{display:block;margin-block:var(--app-space-3)}select{display:block;width:100%;max-width:100%;background:var(--c-bg);color:var(--c-text);border:1px solid var(--c-line);padding:var(--app-space-2)}
p,dd{overflow-wrap:anywhere}.literal{white-space:pre-wrap}article{border-top:1px solid var(--c-line);padding-block:var(--app-space-3)}button:disabled{cursor:not-allowed;opacity:.6}
</style>
