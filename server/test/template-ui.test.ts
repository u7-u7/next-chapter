import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import test, { type TestContext } from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'
import * as routerApi from 'vue-router'
import * as icons from '@lucide/vue'
import ts from 'typescript'
import * as templates from '../../shared/resume-templates.js'
import type { TemplateDraft } from '../../shared/template-drafts.js'
import { resumeSample } from '../../web/src/lib/resumePreview.js'
class ApiError extends Error { constructor(readonly code: string, readonly status: number, message: string) { super(message) } }
const idA = '00000000-0000-4000-8000-000000000011', idB = '00000000-0000-4000-8000-000000000022'
const item = (id: string, revision = 1): TemplateDraft => ({ id, revision, title: '合成排版草稿', content: '# 合成简历\n\n## 项目经历\n原始合成职责', templateId: templates.resumeTemplates[0]!.id, resumeId: null, approvedId: null, updatedAt: '' })
const renderer = vue.createRenderer<object, object>({ createElement: () => ({}), createText: () => ({}), createComment: () => ({}), insert() {}, remove() {}, setText() {}, setElementText() {}, patchProp() {}, parentNode: () => null, nextSibling: () => null })
async function settle(predicate: () => boolean, message: string) { for (let n=0;n<60;n++) { await new Promise<void>(resolve => setImmediate(resolve)); await vue.nextTick(); if (predicate()) return }; assert.ok(predicate(), message) }
interface Controls {
  mode: string; draftTitle: string; draftContent: string; draftId: string; draftRevision: number; dirty: boolean; draftBusy: boolean; draftError: string; conflictId: string; originResume: string|null; savedDrafts: unknown[]
  useTemplate(template: templates.ResumeTemplate): void; preview(template: templates.ResumeTemplate): void; backToCatalog():void; continueDraft():void; saveDraft(asNew?:boolean):Promise<void>; openStored(id:string,kind:'draft'|'approved'):Promise<void>; exportDraft(format:'md'):Promise<void>
}
async function fixture(t: TestContext, request?: (path:string,init:RequestInit)=>Promise<unknown>, initial='/templates') {
  let vm: (vue.ComponentPublicInstance & Controls)|undefined, confirmation=true
  const writes: {path:string;body:Record<string,unknown>}[]=[], events = new Map<string,()=>void>()
  const router=routerApi.createRouter({history:routerApi.createMemoryHistory(),routes:[]})
  const api=async (path:string,init:RequestInit={})=>{
    if(init.body) writes.push({path,body:JSON.parse(String(init.body)) as Record<string,unknown>})
    if(request) { const value=await request(path,init); if(value!==undefined) return value }
    if(path==='/api/template-drafts') return {drafts:[]}
    if(init.method==='PUT') return {...JSON.parse(String(init.body)),id:path.split('/').pop(),revision:2,updatedAt:''}
    if(path.startsWith('/api/template-drafts/')) return item(path.split('/').pop()!)
    throw new Error(path)
  }
  const file='web/src/pages/TemplatesPage.vue', {descriptor}=parse(readFileSync(file,'utf8'),{filename:file})
  const source=compileScript(descriptor,{id:'template-ui'}).content.replace('__expose();','').replace('return __returned__','__expose(__returned__); return __returned__')
  const dependencies:Record<string,unknown>={vue,'vue-router':routerApi,'@lucide/vue':icons,'../../../shared/resume-templates':templates,'../lib/resumePreview':{resumeSample},'../lib/format':{formatDate:(v:string)=>v},'../lib/api':{api,ApiError,downloadFile:async()=>{},errorMessage:(e:unknown)=>e instanceof Error?e.message:'合成错误'}}
  const exports:{default?:vue.Component & {render?:()=>null}}={}
  runInNewContext(ts.transpileModule(source,{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2023}}).outputText,{exports,console,AbortController,crypto:{randomUUID},window:{confirm:()=>confirmation,addEventListener:(n:string,fn:()=>void)=>events.set(n,fn),removeEventListener:(n:string)=>events.delete(n)},require(n:string){if(n in dependencies)return dependencies[n];if(n.endsWith('.vue'))return {default:{}};throw new Error(n)}})
  assert.ok(exports.default);exports.default.render=()=>null
  router.addRoute({path:'/templates',component:exports.default});router.addRoute({path:'/other',component:{render:()=>null}});router.addRoute({path:'/login',name:'auth',component:{render:()=>null}})
  await router.push(initial);await router.isReady()
  const app=renderer.createApp({render:()=>vue.h(routerApi.RouterView,null,{default:({Component}:{Component:vue.VNode})=>Component?vue.cloneVNode(Component,{ref:(v:Element|vue.ComponentPublicInstance|null)=>{if(v&&'$' in v)vm=v as vue.ComponentPublicInstance & Controls}}):null})})
  app.use(router);app.mount({});t.after(()=>app.unmount());assert.ok(vm)
  return {vm,router,writes,events,confirm:(v:boolean)=>{confirmation=v}}
}
test('export does not mark unsaved workspace edits as saved; browsing templates preserves the buffer',async t=>{
  const f=await fixture(t);f.vm.useTemplate(templates.resumeTemplates[0]!);f.vm.draftContent='手工合成编辑';await f.vm.exportDraft('md');assert.equal(f.vm.dirty,true)
  f.vm.preview(templates.resumeTemplates[1]!);f.vm.backToCatalog();f.vm.continueDraft();assert.equal(f.vm.draftContent,'手工合成编辑');assert.equal(f.vm.mode,'edit')
  f.confirm(false);await f.router.push('/other');assert.equal(f.router.currentRoute.value.path,'/templates')
})
test('changing template cancels a pending stored read and its late result cannot replace the current draft',async t=>{
  let done:((v:TemplateDraft)=>void)|undefined
  const f=await fixture(t,async(path,init)=>path.endsWith(idA)&&!init.method?new Promise(resolve=>{done=resolve}):undefined)
  const reading=f.vm.openStored(idA,'draft');await settle(()=>!!done,'read starts');f.vm.useTemplate(templates.resumeTemplates[1]!);f.vm.draftContent='新的手工合成内容';done!(item(idA));await reading
  assert.equal(f.vm.draftContent,'新的手工合成内容');assert.equal(f.vm.draftId,'')
})
test('save as creates another identity, retries unknown responses with the same identity, and preserves later edits',async t=>{
  let attempts=0
  const f=await fixture(t,async(path,init)=>{if(init.method==='PUT'&&++attempts===1)throw new ApiError('network_error',0,'合成响应丢失');return undefined})
  await f.vm.openStored(idA,'draft');f.vm.draftContent+='新副本';await f.vm.saveDraft(true);assert.equal(f.vm.draftId,idA);assert.ok(f.vm.dirty)
  await f.vm.saveDraft(true);assert.equal(f.writes[0]!.path,f.writes[1]!.path);assert.notEqual(f.vm.draftId,idA);assert.equal(f.writes[1]!.body.expectedRevision,0);assert.equal(f.vm.dirty,false)
})
test('revision conflicts retain local edits and provide an explicit reload or save as copy',async t=>{
  const f=await fixture(t,async(path,init)=>{if(init.method==='PUT'&&path.endsWith(idA))throw new ApiError('draft_changed',409,'服务器已有新版本');return undefined})
  await f.vm.openStored(idA,'draft');f.vm.draftContent+='本地修改';await f.vm.saveDraft();assert.equal(f.vm.conflictId,idA);assert.ok(f.vm.draftContent.endsWith('本地修改'));assert.equal(f.vm.draftRevision,1)
  f.confirm(false);await f.vm.openStored(idA,'draft');assert.ok(f.vm.draftContent.endsWith('本地修改'));await f.vm.saveDraft(true);assert.notEqual(f.vm.draftId,idA);assert.equal(f.vm.dirty,false)
})
test('approved deep links load actual approved content and a new deep link respects dirty confirmation',async t=>{
  const f=await fixture(t,async(path)=>path.startsWith('/api/approved/')?{...item(path.split('/').pop()!),resumeId:idB,taskId:idA,version:3,createdAt:''}:undefined,'/templates?approved='+idA)
  await settle(()=>f.vm.mode==='edit'&&!f.vm.draftBusy,'approved deep link resolves');assert.equal(f.vm.originResume,idB);assert.equal(f.vm.draftId,'');assert.equal(f.router.currentRoute.value.query.approved,undefined)
  f.vm.draftContent+='手工修改';f.confirm(false);await f.router.push('/templates?approved='+idB);assert.equal(f.router.currentRoute.value.query.approved,undefined);assert.ok(f.vm.draftContent.endsWith('手工修改'))
  f.confirm(true);await f.router.push('/templates?approved='+idB);await settle(()=>!f.vm.draftBusy&&!f.vm.draftContent.endsWith('手工修改'),'new approved intent loads after confirmation')
})
test('the latest stored draft request wins even when an older request ignores cancellation',async t=>{
  let done:((v:TemplateDraft)=>void)|undefined
  const f=await fixture(t,async(path,init)=>path.endsWith(idA)&&!init.method?new Promise(resolve=>{done=resolve}):undefined)
  const reading=f.vm.openStored(idA,'draft');await settle(()=>!!done,'A pending');await f.vm.openStored(idB,'draft');f.vm.draftContent+='B本地编辑';done!(item(idA));await reading
  assert.equal(f.vm.draftId,idB);assert.ok(f.vm.draftContent.endsWith('B本地编辑'))
})
test('a successful save acknowledges its snapshot without overwriting edits made while awaiting the response',async t=>{
  let done:((v:TemplateDraft)=>void)|undefined
  const f=await fixture(t,async(path,init)=>init.method==='PUT'?new Promise(resolve=>{done=resolve}):undefined)
  await f.vm.openStored(idA,'draft');f.vm.draftTitle='保存时的标题';const saving=f.vm.saveDraft();await settle(()=>!!done,'save pending')
  f.vm.draftTitle='继续编辑的新标题';f.vm.draftContent+='后续修改';done!({...item(idA,2),title:'保存时的标题'});await saving
  assert.equal(f.vm.draftTitle,'继续编辑的新标题');assert.ok(f.vm.draftContent.endsWith('后续修改'));assert.equal(f.vm.draftRevision,2);assert.equal(f.vm.dirty,true)
})
test('account expiry immediately clears personal buffers and aborts pending writes, ignoring late acknowledgements',async t=>{
  let done:((v:TemplateDraft)=>void)|undefined, signal:AbortSignal|undefined
  const f=await fixture(t,async(path,init)=>{if(init.method==='PUT'){signal=init.signal??undefined;return new Promise(resolve=>{done=resolve})}return undefined})
  await f.vm.openStored(idA,'draft');f.vm.draftContent+='尚未保存';const saving=f.vm.saveDraft();await settle(()=>!!done,'save pending');f.events.get('session-expired')?.()
  assert.equal(f.vm.draftContent,'');assert.equal(f.vm.draftId,'');assert.equal(f.vm.savedDrafts.length,0);assert.equal(signal?.aborted,true)
  done!(item(idA,2));await saving;assert.equal(f.vm.draftContent,'');assert.equal(f.vm.draftId,'');assert.equal(f.vm.dirty,false)
})
