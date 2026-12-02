import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { parse, compileScript, compileTemplate } from '@vue/compiler-sfc'
import type { CareerClaim } from '../../types/career'
import { initialBlocks, mergeBlocks, splitBlock, validPartition, validGroups, previewBlocks, blockEligible, type CompositionGroup } from './compositionBlocks'
let seq = 0; const id = () => `block-${++seq}`
const claim = (group: string): CareerClaim => ({ id: `c-${group}`, group_id: group, kind: 'experience', field: 'statement', value: '<script>原文</script>', status: 'confirmed', origin: 'source_literal', evidence: [], evidence_use: 'none', rule_id: null })
const groups = (): CompositionGroup[] => ['a', 'b', 'c'].map(id => ({ id, claims: [claim(id)] }))
test('defaults locked; full ordered partition survives merge and every split boundary without changing input', () => {
  const g = groups(), before = JSON.stringify(g); let b = initialBlocks(g, id)
  assert.ok(validPartition(g, b)); assert.deepEqual(previewBlocks(g, b), [])
  b[0]!.Confirmed = true; b[0]!.Movable = true
  b = mergeBlocks(b, 0, id); assert.ok(validPartition(g,b)); assert.equal(b[0]!.Confirmed,false)
  b = mergeBlocks(b, 0, id)
  for (const boundary of [1,2]) { const s = splitBlock(b,0,boundary,id); assert.ok(validPartition(g,s)); assert.ok(s.every(b=>!b.Confirmed&&!b.Movable)) }
  assert.equal(JSON.stringify(g),before)
})
test('rejects omission duplication reordering malformed claims and duplicate block identifiers', () => {
  const g = groups(), b = initialBlocks(g,id)
  assert.equal(validPartition(g,b.slice(1)),false)
  assert.equal(validPartition(g,[b[1]!,b[0]!,b[2]!]),false)
  assert.equal(validPartition(g,[b[0]!,b[0]!,b[2]!]),false)
  assert.equal(validGroups([g[0]!,g[0]!]),false)
  assert.equal(validGroups([{id:'wrong',claims:[claim('a')]}]),false)
  assert.equal(validGroups([]),false)
})
test('only all-confirmed supported fields can enter candidate preview; unclassified is permitted but not redacted', () => {
  const g = groups(), b = initialBlocks(g,id); b[0]!.Confirmed=true; b[0]!.Movable=true
  assert.equal(previewBlocks(g,b).length,1)
  for (const patch of [{status:'proposed'}, {kind:'alien'}, {field:'alien'}, {kind:'jd_requirement'}]) {
    const changed=structuredClone(g); Object.assign(changed[0]!.claims[0]!,patch)
    assert.equal(blockEligible(changed,b[0]!),false); assert.equal(previewBlocks(changed,b).length,0)
  }
  g[0]!.claims[0]!.kind='unclassified'; assert.equal(previewBlocks(g,b)[0]!.groups[0]!.claims[0]!.value,'<script>原文</script>')
  b[0]!.Confirmed=false; assert.equal(previewBlocks(g,b).length,0)
})
test('SFC compiles, scope/source watcher synchronously resets draft; no API/model or HTML injection', () => {
  const source=readFileSync(new URL('./CareerCompositionBlocks.vue',import.meta.url),'utf8')
  const {descriptor,errors}=parse(source); assert.deepEqual(errors,[])
  const script=compileScript(descriptor,{id:'blocks'}); assert.ok(script.content)
  const template=compileTemplate({source:descriptor.template!.content,filename:'CareerCompositionBlocks.vue',id:'blocks'}); assert.deepEqual(template.errors,[])
  assert.match(source,/props.scopeKey, props.sourceKey, props.groups/); assert.match(source,/flush: 'sync'/)
  assert.match(source,/discardedDirty: wasDirty/); assert.doesNotMatch(source,/v-html|fetch\(|axios|@\/api/)
  assert.match(source,/公司、职位、日期/); assert.match(source,/不是自动脱敏/); assert.match(source,/不代表同意传送/)
})

import * as vue from 'vue'
import * as helpers from './compositionBlocks'
import { fixture } from '../../test-utils/vueFixture'
test('mounted editor clears dirty confirmations synchronously for either pin/scope/group change and emits snapshots', t => {
  const f = fixture(t)
  const source = readFileSync(new URL('./CareerCompositionBlocks.vue', import.meta.url), 'utf8')
  const { descriptor } = parse(source)
  const script = compileScript(descriptor, { id: 'blocks' }).content.replace('__expose();', '').replace('return __returned__', '__expose(__returned__); return __returned__').replace('crypto.randomUUID()', 'makeId()')
  const compiled = f.evaluate("import { makeId } from 'ids';\n" + script, { vue, './compositionBlocks': helpers, ids: { makeId: id } })
  const g = vue.reactive(groups()); const events: any[] = []
  const { vm } = f.mount(compiled.default, { scopeKey: 'u1:t1', sourceKey: 'resume1:r1:hash:jd1:r1:hash', groups: g, onChange: (v: unknown) => events.push(v) })
  vm.confirm(0, { target: { checked: true } }); vm.movable(0, { target: { checked: true } })
  assert.equal(vm.preview.length, 1); assert.equal(vm.dirty, true)
  vm.$.props.sourceKey = 'resume1:r1:hash:jd1:r2:newhash'
  assert.equal(vm.preview.length, 0); assert.equal(vm.dirty, false); assert.equal(vm.discarded, true)
  vm.confirm(0, { target: { checked: true } }); vm.$.props.scopeKey = 'u2:t1'
  assert.equal(vm.blocks[0].Confirmed, false); assert.equal(vm.discarded, true)
  vm.confirm(0, { target: { checked: true } }); g[0]!.claims[0]!.value='changed source'
  assert.equal(vm.blocks[0].Confirmed, false); assert.equal(vm.dirty, false)
  events.at(-1).blocks[0].Confirmed=true
  assert.equal(vm.blocks[0].Confirmed,false)
})
test('saved explicit confirmations restore only in bound instance; disabled or scope drift cannot edit or reuse them', t => {
 const f=fixture(t), source=readFileSync(new URL('./CareerCompositionBlocks.vue',import.meta.url),'utf8')
 const {descriptor}=parse(source)
 const script=compileScript(descriptor,{id:'blocks'}).content.replace('__expose();','').replace('return __returned__','__expose(__returned__); return __returned__').replace('crypto.randomUUID()','makeId()')
 const compiled=f.evaluate("import {makeId} from 'ids';\n"+script,{vue,'./compositionBlocks':helpers,ids:{makeId:id}})
 const g=groups(), saved=initialBlocks(g,id);saved[0]!.Confirmed=true;saved[0]!.Movable=true
 const {vm}=f.mount(compiled.default,{scopeKey:'u1:t1',sourceKey:'r1:j1',groups:g,savedBlocks:saved,disabled:true})
 assert.equal(vm.blocks[0].Confirmed,true);vm.confirm(0,{target:{checked:false}});assert.equal(vm.blocks[0].Confirmed,true)
 vm.$.props.scopeKey='u2:t1';assert.equal(vm.blocks[0].Confirmed,false);assert.equal(vm.preview.length,0)
})
