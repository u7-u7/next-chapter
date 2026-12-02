import assert from 'node:assert/strict'
import { test } from 'node:test'
import { createInterviewAccessGate } from './interviewAccess'
function deferred() { let resolve!: ()=>void; const promise = new Promise<void>(r=>{resolve=r}); return {promise,resolve} }
test('access loss clears source selection and old recovery read cannot unlock after a newer denial',async()=>{
 const state={lost:false,checking:false,error:''}, old=deferred();let cleared=0,reads=0
 const gate=createInterviewAccessGate(state,async()=>{reads++;await old.promise},()=>{},()=>{cleared++})
 gate.lose();assert.equal(state.lost,true);assert.equal(reads,0);const pending=gate.recover();gate.lose();old.resolve();await pending
 assert.equal(state.lost,true);assert.equal(state.checking,false);assert.equal(cleared,2)
})
test('only explicit successful current-scope read unlocks; recovery has no preview/confirm hook',async()=>{
 const state={lost:true,checking:false,error:''};let reads=0,scopeChecks=0
 const gate=createInterviewAccessGate(state,async()=>{reads++},()=>{scopeChecks++},()=>{})
 assert.equal(reads,0);await gate.recover();assert.equal(state.lost,false);assert.equal(reads,1);assert.equal(scopeChecks,2)
})
test('failed recovery stays locked and unmount cancels pending recovery without resurrecting sources',async()=>{
 const state={lost:true,checking:false,error:''}
 const gate=createInterviewAccessGate(state,async()=>{throw Error('denied')},()=>{},()=>{})
 await gate.recover();assert.equal(state.lost,true);assert.ok(state.error)
 const old=deferred(), other={lost:true,checking:false,error:''};const closed=createInterviewAccessGate(other,()=>old.promise,()=>{},()=>{})
 const pending=closed.recover();closed.dispose();old.resolve();await pending;assert.equal(other.lost,true)
})
