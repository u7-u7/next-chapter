<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ClipboardCopy } from '@lucide/vue'
import { applicationFields, fieldText, invalidFields } from '../lib/applicationFields'
const props = defineProps<{ text: string; role?: string }>()
const expanded = ref(false), fields = ref(applicationFields('', ''))
const preview = computed(()=>fieldText(fields.value))
const invalid = computed(()=>invalidFields(fields.value))
const result = ref(''), copying = ref(false)
function toggle() {
  expanded.value = !expanded.value
  result.value = ''
  fields.value = expanded.value ? applicationFields(props.text, props.role) : []
}
watch(()=>[props.text,props.role],()=>{ if(expanded.value)toggle() })
watch(preview,()=>{ result.value='' })
async function copy() {
  if(!preview.value || copying.value || invalid.value.length)return
  const confirmed=preview.value
  copying.value=true
  try {
    await navigator.clipboard.writeText(confirmed)
    if(confirmed===preview.value)result.value='已复制选中字段。请在招聘页打开下一程扩展，粘贴后核对网站与字段。'
  } catch {result.value='浏览器未允许复制，请手动选中下方预览复制。'}
  finally {copying.value=false}
}
</script>
<template>
  <div class="prepare">
    <button type="button" class="text-button" :aria-expanded="expanded" @click="toggle"><ClipboardCopy :size="15"/>{{expanded?'收起并清空':'准备网申字段'}}</button>
    <section v-if="expanded">
      <p>仅识别带标签的字段，如「姓名：林晓」。只复制你勾选的内容。请先核实候选值，缺失项可以手填。若网站分开询问姓和名，请分别填写「姓氏」和「名字」（不含姓）。本页不会联系招聘方，剪贴板内容可能同步到其他设备。</p>
      <div class="fields">
        <div class="field-item" v-for="field in fields" :key="field.label">
          <label><input type="checkbox" v-model="field.selected" :disabled="copying" :aria-label="'复制'+field.label"/>{{field.label}}</label>
          <input type="text" v-model="field.value" :aria-label="'网申'+field.label" autocomplete="off" :maxlength="field.label==='自我介绍'?500:100" :disabled="copying" placeholder="可选"/>
        </div>
      </div>
      <div class="row">
        <button type="button" class="button small" :disabled="!preview || copying || !!invalid.length" @click="copy">复制已选字段</button>
        <button type="button" class="text-button" :disabled="copying" @click="toggle">取消</button>
      </div>
      <p v-if="invalid.length" class="error" role="alert">{{invalid.join('、')}}格式不正确或为空，请修改或取消勾选。毕业时间请填写年-月，工作年限填写数字。主页请使用不带查询参数的 HTTPS 个人链接。</p>
      <p role="status">{{ result }}</p>
      <pre v-if="preview">{{ preview }}</pre>
      <small>在 Chrome 或 Edge 中使用「下一程」网申扩展可填入空白字段。核对无误后再自行提交。收起只清空本页选项，不会清除系统剪贴板。</small>
    </section>
  </div>
</template>
<style scoped>
.prepare{margin:12px 0;min-width:0}
section{background:var(--soft);border-radius:12px;padding:16px;font-size:var(--text-secondary);line-height:1.7}
.fields{display:grid;gap:12px;grid-template-columns:repeat(auto-fit,minmax(min(100%,215px),1fr));margin:14px 0}
.field-item label{display:flex;align-items:center;gap:8px;margin-bottom:5px}
.fields input[type=checkbox]{accent-color:var(--primary);width:16px;height:16px;margin:0}
.fields input[type=text]{width:100%;min-width:0;padding:9px 10px;color:var(--ink);background:var(--surface);border:1px solid var(--line);border-radius:7px}
pre{white-space:pre-wrap;overflow-wrap:anywhere;font:inherit;background:var(--surface);padding:10px;border-radius:7px}
small{font-size:var(--text-secondary);display:block;line-height:1.6;color:var(--muted)}
</style>
