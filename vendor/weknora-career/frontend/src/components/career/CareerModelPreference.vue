<script setup lang="ts">
import{computed,onMounted,onUnmounted,ref,watch}from 'vue'
import{careerPreferencesClient}from '../../api/careerPreferences'
import type{CareerScopeGuard}from '../../views/career/scope'
import type{PreferencePage}from '../../types/careerPreferences'
import{requireSuccess,latestRead}from '../../views/career/state'
import{validPreferences,preferenceError}from '../../views/career/preferences'
import{preferenceStatus}from '../../views/career/preferences'
const props=defineProps<{scope:CareerScopeGuard;modelIds:string[];disabled?:boolean;refreshKey?:number}>(),emit=defineEmits<{choose:[id:string];blocked:[value:boolean]}>()
const page=ref<PreferencePage|null>(null),error=ref(''),loading=ref(false),read=latestRead()
const blocked=computed(()=>!page.value||!page.value.preferences.allow_model_transmission||page.value.usage.remaining_requests<=0)
const preferred=computed(()=>{const id=page.value?.preferences.preferred_chat_model_id;return id&&props.modelIds.includes(id)?id:''})
watch(blocked,value=>emit('blocked',value),{immediate:true})
function choosePreferred(){
 if(!props.scope.ensureCurrent()||props.disabled||loading.value||blocked.value||!preferred.value)return
 emit('choose',preferred.value)
}
async function load(){if(!props.scope.ensureCurrent()){read.cancel();page.value=null;return};const t=read.start();loading.value=true;error.value='';try{const r=requireSuccess(await careerPreferencesClient(props.scope).get(t.signal));if(!validPreferences(r.data))throw new Error('invalid preferences');if(t.isCurrent())page.value=r.data}catch(e){if(t.isCurrent()){page.value=null;error.value=preferenceError(e);if([401,403].includes(preferenceStatus(e)??0))props.scope.invalidate()}}finally{if(t.isCurrent())loading.value=false}}
watch(()=>props.refreshKey,()=>{void load()})
onMounted(()=>{void load();window.addEventListener('focus',load)});onUnmounted(()=>{read.cancel();page.value=null;emit('blocked',true);window.removeEventListener('focus',load)})
</script>
<template><aside class="career-notice"><p v-if="loading" role="status">正在核对个人模型权限与预算…</p><p v-if="error" role="alert">{{ error }}</p><p v-if="page">个人发送：{{ page.preferences.allow_model_transmission?'已允许逐次同意后发送':'已关闭' }}；UTC {{ page.usage.utc_date }} 上次核对：已预留 {{ page.usage.reserved_requests }} 次，剩余 {{ page.usage.remaining_requests }} 次。</p><p v-if="blocked">请先保存个人发送偏好并留有请求额度；部署允许与逐次同意仍分别需要。</p><button type="button" :disabled="disabled||loading" @click="load">核对个人权限与预算</button><button v-if="preferred" type="button" :disabled="disabled||loading||blocked" @click="choosePreferred">使用我的默认模型</button><RouterLink to="/career/settings">管理个人设置 →</RouterLink></aside></template>
