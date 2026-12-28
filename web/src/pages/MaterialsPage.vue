<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { Plus, ArrowRight, BookOpen, Check, RefreshCw } from '@lucide/vue'
import type { Experience } from '../../../shared/workspace'
import type { RagDocument } from '../../../shared/contracts'
import type { DocumentVersion } from '../../../shared/document-versions'
import { api, errorMessage } from '../lib/api'
import { evidenceRows, experienceText, fields } from '../lib/evidence'
import { stashIntent } from '../lib/aiIntent'
import { createRewriteDiff } from '../lib/rewriteReview'

const route = useRoute(), router = useRouter()
const example = ref(route.query.example==='1')
const sample = { resume:'林晓 · 测试工程师\n使用 Python 和 pytest 编写支付流程自动化测试。\n分析接口日志，定位重复扣款原因。', job:'熟练使用 Python 和 pytest\n有持续集成工具 Jenkins 使用经验\n能够通过日志定位接口问题' }
const tab = ref<'match'|'library'|'compare'>(route.query.tab==='library' ? 'library' : 'match')
const items = ref<Experience[]>([]), selected = ref<string[]>([]), editor = ref<Experience>(), baseline = ref('')
const error = ref(''), reading = ref(false), saving = ref(false), feedback = ref('')
const resumes = ref<RagDocument[]>([]), jobs = ref<RagDocument[]>([])
const resume = ref(''), job = ref(''), compare = ref(''), before = ref(''), after = ref('')
const leftText = ref(''), rightText = ref(''), jobText = ref('')
const leftVersions = ref<DocumentVersion[]>([]), rightVersions = ref<DocumentVersion[]>([])
const loadingText = ref(false), sourceError = ref('')
const chosen = computed(() => example.value ? [] : items.value.filter(item => selected.value.includes(item.id)))
const rows = computed(() => evidenceRows(jobText.value,leftText.value,chosen.value))
const diff = computed(() => leftText.value && rightText.value && leftText.value.length<=200000 && rightText.value.length<=200000 ? createRewriteDiff(leftText.value,rightText.value) : null)
const changed = computed(() => !!editor.value && JSON.stringify(editor.value)!==baseline.value)
const canLeave = () => !changed.value || window.confirm('离开将放弃尚未保存的经历，继续吗？')
onBeforeRouteLeave(to=>to.name==='auth'||(!saving.value && canLeave()))
let loadController:AbortController|undefined, sourceController:AbortController|undefined
onUnmounted(()=>{loadController?.abort();sourceController?.abort()})
async function load() {
  loadController?.abort()
  const ctl = loadController = new AbortController()
  reading.value=true; error.value=''
  try {
    const docs = (kind:string)=>api<{documents:RagDocument[]}>('/api/documents?kind='+kind,{signal:ctl.signal})
    const [library,r,j]=await Promise.all([api<{items:Experience[]}>('/api/experiences',{signal:ctl.signal}),docs('resume'),docs('job')])
    if (ctl.signal.aborted) return
    items.value=library.items; resumes.value=r.documents.filter(d=>d.status==='ready'); jobs.value=j.documents.filter(d=>d.status==='ready')
    const pick=(list:RagDocument[],id:unknown)=>list.find(d=>d.id===id)?.id || (!id && list.length===1 ? list[0].id : '')
    compare.value=resumes.value.some(d=>d.id===compare.value)?compare.value:''
    resume.value=pick(resumes.value,route.query.resume || resume.value); job.value=pick(jobs.value,route.query.job || job.value)
    if ((route.query.job && !job.value) || (route.query.resume && !resume.value)) error.value='指定资料已归档、尚未就绪或不可用，请重新选择。'
    await readSources()
  } catch(cause){if (!ctl.signal.aborted) error.value=errorMessage(cause)}
  finally{if(!ctl.signal.aborted)reading.value=false}
}
watch(()=>[route.query.job,route.query.resume],load,{immediate:true})
watch(resume,()=>{before.value='';leftVersions.value=[]})
watch(compare,()=>{after.value='';rightVersions.value=[]})
watch([resume,job,compare,before,after,tab],()=>{ if(!reading.value)void readSources() })
async function readSources() {
  sourceController?.abort()
  const ctl=sourceController=new AbortController()
  loadingText.value=true;sourceError.value='';leftText.value='';rightText.value='';jobText.value=''
  const read=async(id:string,kind:string,version='')=>{
    if(!id)return ''
    const path='/api/documents/'+id+(version?'/versions/'+version:'')+'/text?kind='+kind
    return (await api<{text:string}>(path,{signal:ctl.signal})).text
  }
  const versions=async(id:string)=>id ? (await api<{versions:DocumentVersion[]}>('/api/documents/'+id+'/versions?kind=resume',{signal:ctl.signal})).versions : []
  try {
    if(tab.value==='library')return
    if(example.value && tab.value==='match'){leftText.value=sample.resume;jobText.value=sample.job;return}
    const comparing=tab.value==='compare'
    const [a,b,lv,rv]=await Promise.all([read(resume.value,'resume',comparing?before.value:''),comparing?read(compare.value,'resume',after.value):read(job.value,'job'),versions(comparing?resume.value:''),versions(comparing?compare.value:'')])
    if(ctl.signal.aborted)return
    leftText.value=a
    if(comparing){rightText.value=b;leftVersions.value=lv;rightVersions.value=rv}else jobText.value=b
  } catch(cause){if(!ctl.signal.aborted)sourceError.value=errorMessage(cause)}
  finally{if(!ctl.signal.aborted)loadingText.value=false}
}
function edit(item?:Experience) {
  if(!canLeave())return
  editor.value=item?{...item}:{id:crypto.randomUUID(),title:'',background:'',responsibility:'',challenge:'',action:'',outcome:'',skills:'',revision:0}
  baseline.value=JSON.stringify(editor.value);feedback.value=''
}
async function save(remove=false) {
  const entry=editor.value
  if(!entry||saving.value||remove&&!window.confirm('永久删除这条经历？已用于其他草稿或会话的文字会保留。'))return
  saving.value=true;error.value=''
  try {
    const {id,...body}=entry
    const saved=await api<Experience>('/api/experiences/'+id,{method:remove?'DELETE':'PUT',body:JSON.stringify(remove?{revision:entry.revision}:body)})
    items.value=items.value.filter(i=>i.id!==id)
    if(!remove)items.value.unshift(saved)
    else selected.value=selected.value.filter(k=>k!==id)
    editor.value=undefined;feedback.value=remove?'经历已删除。':'经历已保存。可以勾选后用于岗位匹配。'
  } catch(cause){error.value=errorMessage(cause)}finally{saving.value=false}
}
function prepare(path:string) {
  const prompt=path==='/rewrite'?'结合我勾选的个人经历优化简历，缺少证据的内容请列为问题。':path==='/interview'?'针对岗位要求和我提供的经历提出具体追问，每轮一个问题。':'请逐条对照岗位要求与个人简历，给出对应原文、缺少的证据和可执行的补充建议。'
  const message=[prompt,...chosen.value.map(experienceText)].join('\n\n')
  if(message.length>(path==='/assistant'?12000:11600)){error.value='所选经历较长，请精简或分次选择。';return}
  void router.push({path,query:{resume:resume.value||undefined,job:job.value||undefined,intent:stashIntent(message)}})
}
</script>
<template>
  <div class="materials">
    <header class="page-header"><div><p class="eyebrow">YOUR EXPERIENCE</p><h1>经历与匹配</h1><p>从真实经历里找证据，看看岗位还需要什么。</p></div>
    <button class="button secondary small" :disabled="reading||saving" @click="load"><RefreshCw :size="15"/>刷新</button></header>
    <nav class="tabs" aria-label="准备工具">
      <button v-for="(label,key) in { match:'岗位匹配',library:'经历素材库',compare:'简历对比' } as const" :key="key" :aria-pressed="tab===key" @click="tab=key">{{ label }}</button>
    </nav>
    <p v-if="error" role="alert" class="error">{{ error }}</p><p v-if="feedback" role="status" class="success">{{ feedback }}</p>
    <section v-show="tab==='library'" class="library">
      <div class="card"><div class="card-heading"><h2>我的经历</h2><button class="button small" :disabled="saving" @click="edit()"><Plus :size="16"/>添加经历</button></div>
        <a class="text-button" href="/offline/index.html" target="_blank" rel="noopener">离线查看与编辑 ↗</a>
        <p v-if="!items.length">把一次遇到的困难、采取的行动和可核实的成果写下来。以后可以反复用在简历和面试中。</p>
        <button v-for="item in items" :key="item.id" class="item" :disabled="saving" @click="edit(item)"><strong>{{ item.title }}</strong><small>{{ item.skills || item.responsibility || '继续补充' }}</small></button>
      </div>
      <form v-if="editor" class="card" @submit.prevent="save()"><fieldset :disabled="saving">
        <label v-for="[field,label] in fields" :key="field" class="field">{{ label }}
          <input v-if="field==='title'||field==='skills'" v-model="editor[field]" :maxlength="field==='title'?120:300" :required="field==='title'"/>
          <textarea v-else v-model="editor[field]" rows="2" maxlength="2000"/>
        </label>
        <div class="row"><button class="button" :disabled="!editor.title.trim()">保存经历</button><button type="button" class="text-button" @click="canLeave() && (editor=undefined)">取消</button><button v-if="editor.revision" type="button" class="text-button" @click="save(true)">删除经历</button></div>
      </fieldset></form>
      <div v-else class="card empty-state"><BookOpen :size="34"/><h2>从一个项目开始</h2><p>素材独立保存，勾选后可在 AI 页面核对发送内容。</p><button class="text-button" @click="tab='match'">去匹配岗位 →</button></div>
    </section>
    <section v-if="tab!=='library'" class="card">
      <div v-if="example && tab==='match'" class="notice"><strong>示例 · 自动化测试开发</strong><p>以下为虚构简历和岗位，不保存、不发送给模型。</p><pre>{{sample.resume}}</pre><button class="text-button" @click="example=false; readSources();router.replace('/materials')">改用我的资料 →</button></div>
      <div v-else class="sources">
        <div><label class="field">{{ tab==='compare'?'第一份简历':'我的简历' }}<select v-model="resume"><option value="">选择简历</option><option v-for="r in resumes" :key="r.id" :value="r.id">{{ r.title }}</option></select></label>
          <label v-if="tab==='compare'" class="field">对比版本<select v-model="before"><option value="">当前版本</option><option v-for="v in leftVersions" :key="v.id" :value="v.id">第 {{ v.number }} 版 · {{ v.title }}</option></select></label>
          <RouterLink v-if="!resumes.length" class="text-button" to="/resumes?upload=1">导入或粘贴简历 →</RouterLink></div>
        <div v-if="tab==='compare'"><label class="field">第二份简历<select v-model="compare"><option value="">选择简历</option><option v-for="r in resumes" :key="r.id" :value="r.id">{{ r.title }}</option></select></label>
          <label class="field">对比版本<select v-model="after"><option value="">当前版本</option><option v-for="v in rightVersions" :key="v.id" :value="v.id">第 {{ v.number }} 版 · {{ v.title }}</option></select></label></div>
        <div v-else><label class="field">目标岗位<select v-model="job"><option value="">选择岗位</option><option v-for="j in jobs" :key="j.id" :value="j.id">{{ j.title }} {{ j.company }}</option></select></label>
          <RouterLink v-if="!jobs.length" class="text-button" to="/jobs?new=1">粘贴岗位描述 →</RouterLink></div>
      </div>
      <p v-if="loadingText" role="status">正在读取所选资料…</p><p v-if="sourceError" role="alert" class="error">{{ sourceError }}</p>
      <template v-if="tab==='compare'">
        <p v-if="!leftText || !rightText">可以选择同一份简历的不同历史版本，或两份不同的简历。</p>
        <p v-else-if="!diff">内容超过可比较上限，未截断原文。</p>
        <template v-else><h2>{{ diff.changes.length ? '共 '+diff.changes.length+' 处变化' : '正文一致' }}</h2>
          <div v-for="change in diff.changes" :key="change.id" class="sources change"><pre>{{ change.before || '（新增）' }}</pre><pre>{{ change.after || '（删除）' }}</pre></div>
        </template>
      </template>
      <template v-else>
        <div v-if="!example" class="row"><strong>补充经历</strong><button class="text-button" @click="tab='library'">管理素材 →</button></div>
        <div v-if="!example" class="choices"><label v-for="item in items" :key="item.id"><input v-model="selected" type="checkbox" :value="item.id"/> {{ item.title }}</label></div>
        <h2>逐条核对岗位要求</h2>
        <p class="fine-print">在本机查找相同词语和明确写出的经验年限，不调用模型。请核对原文是否能说明实际能力。</p>
        <p v-if="!jobText || (!leftText && !chosen.length)" class="empty-state">选择一份目标岗位，再选择简历或经历。</p>
        <p v-else-if="!rows.length" class="notice">没有可拆分的岗位要求，请补充岗位正文。</p>
        <template v-else><div class="match captions" aria-hidden="true"><span>岗位要求</span><span>原文证据</span><span>核对建议</span></div><div v-for="(row,index) in rows" :key="index" class="match">
          <strong>{{ row.requirement }}</strong>
          <div v-if="row.best">
            <RouterLink v-if="!example && row.best.label==='简历'" :to="{path:'/resumes',query:{document:resume}}" class="text-button">简历原文 ↗</RouterLink>
            <span v-else class="badge">{{ row.best.label }}</span>
            <p>{{ row.best.text }}</p>
            <small v-if="row.best.overlap.length">相同词语 · {{ row.best.overlap.slice(0,5).join('、') }}</small>
            <p v-if="row.separate"><small>年限原文 · {{ row.separate.label }}</small><br>{{ row.separate.text }}</p>
          </div>
          <span v-else>未找到直接证据</span>
          <p>{{ row.advice ?? (row.best?'核对个人贡献和结果':'如有相关经历，请补充具体案例') }}</p>
        </div></template>
        <div v-if="!example" class="row actions"><button class="button" :disabled="!jobText||!leftText" @click="prepare('/assistant')">AI 深入分析 <ArrowRight :size="15"/></button>
          <button class="button secondary" :disabled="!leftText" @click="prepare('/rewrite')">按经历优化简历</button>
          <button class="button secondary" :disabled="!jobText && !leftText && !chosen.length" @click="prepare('/interview')">练习面试</button></div>
        <p v-if="!example" class="fine-print">进入下一页核对所选资料并确认后，才会发送给模型。</p>
      </template>
    </section>
  </div>
</template>
<style scoped>
.tabs,.choices,.actions{display:flex;flex-wrap:wrap;gap:12px;margin:14px 0}.tabs button{color:var(--muted);background:transparent;border:none;border-bottom:2px solid transparent;padding:10px 5px}.tabs button[aria-pressed=true]{color:var(--primary);border-color:currentColor}
.sources,.library,.match{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:18px}.library{grid-template-columns:minmax(15rem,1fr) minmax(0,1.6fr);align-items:start}.item{background:none;border:0;text-align:left;color:inherit;width:100%}.item,.match,.change{padding:18px 0;border-top:1px solid var(--line);overflow-wrap:anywhere}.match{grid-template-columns:1fr 1.4fr 1fr;margin-top:15px}.match small,.item small{display:block;color:var(--muted);margin-top:6px}.choices label{padding:7px 12px;border:1px solid var(--line);border-radius:8px}.choices input{width:auto;accent-color:var(--primary)}.field{display:grid;margin-bottom:12px}fieldset{border:0;margin:0;padding:0;min-width:0}pre{white-space:pre-wrap;overflow-wrap:anywhere;padding:12px;background:var(--soft);font:inherit;margin:0}.actions{margin-top:24px}.materials :is(select,input){max-width:100%;min-width:0}
.captions{color:var(--muted);font-size:var(--text-secondary);padding-bottom:0}.match + .match{margin-top:8px}.captions+.match{border-top:0}
@media(max-width:740px){.captions{display:none}.sources,.library,.match{grid-template-columns:minmax(0,1fr);gap:8px}}
</style>
