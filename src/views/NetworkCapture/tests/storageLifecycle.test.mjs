import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createRenderer, h } from 'vue'
import ts from 'typescript'
const queue=[]
globalThis[Symbol.for('testcenter.capture.storage.test')]={}
for(const method of ['storage','verifyArchive','reclaim'])globalThis[Symbol.for('testcenter.capture.storage.test')][method]=(...args)=>new Promise((resolve,reject)=>queue.push({method,args,resolve,reject}))
const url=value=>'data:text/javascript;base64,'+Buffer.from(value).toString('base64')
const api=url("export const captureApi=globalThis[Symbol.for('testcenter.capture.storage.test')]")
const code=ts.transpileModule(readFileSync(new URL('../composables/useCaptureStorage.ts',import.meta.url),'utf8'),{compilerOptions:{target:ts.ScriptTarget.ES2022,module:ts.ModuleKind.ESNext}}).outputText.replace(/from ['"]vue['"]/g,`from '${import.meta.resolve('vue')}'`).replace(/from ['"]@\/api\/networkCapture['"]/g,`from '${api}'`)
const {useCaptureStorage}=await import(url(code))
const renderer=createRenderer({createElement:()=>({}),createText:()=>({}),createComment:()=>({}),setText(){},setElementText(){},patchProp(){},insert(){},remove(){},parentNode:()=>null,nextSibling:()=>null})
function fixture(){let state;const app=renderer.createApp({setup(){state=useCaptureStorage();return()=>h('div')}});app.mount({});return {state,unmount:()=>app.unmount()}}
test('storage is manual, single-flight and cancellation discards late results',async()=>{
 const {state,unmount}=fixture();assert.equal(queue.length,0)
 const first=state.load('first'),request=queue.shift();await state.load('second');assert.equal(queue.length,0)
 state.reset();assert.equal(request.args.at(-1).aborted,true)
 const second=state.load('second'),next=queue.shift();request.resolve({host_bytes:1});await first;assert.equal(state.usage.value,undefined);assert.equal(state.busy.value,true)
 next.resolve({host_bytes:2});await second;assert.equal(state.usage.value.host_bytes,2);unmount()
})
test('verification replaces same-archive result and errors never produce success',async()=>{
 const {state,unmount}=fixture()
 for(const records of [1,2]){const pending=state.verify('one','native.mitm');queue.shift().resolve({name:'native.mitm',records});await pending}
 assert.equal(state.checks.value.length,1);assert.equal(state.checks.value[0].records,2)
 const failed=state.reclaim('one');queue.shift().reject(new Error('synthetic incomplete'));assert.equal(await failed,undefined);assert.match(state.error.value,/incomplete/)
 const late=state.verify('one','native-edited.mitm'),req=queue.shift();unmount();req.resolve({name:'native-edited.mitm'});await late;assert.equal(state.checks.value.length,0);assert.equal(req.args.at(-1).aborted,true)
 await state.load('after-unmount');assert.equal(queue.length,0)
})
