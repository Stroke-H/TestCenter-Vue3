import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createRenderer, h } from 'vue'
import ts from 'typescript'
const dataURL = value => 'data:text/javascript;base64,'+Buffer.from(value).toString('base64')
const imports = dataURL('export const captureImportLimit=8*1024*1024')
const code = ts.transpileModule(readFileSync(new URL('../composables/useCaptureImportPreview.ts',import.meta.url),'utf8'),{compilerOptions:{target:ts.ScriptTarget.ES2022,module:ts.ModuleKind.ESNext}}).outputText
 .replace(/from ['"]vue['"]/g,`from '${import.meta.resolve('vue')}'`).replace(/from ['"]\.\.\/utils\/importPreview['"]/g,`from '${imports}'`).replace(/new URL\([^\n]+import.meta.url\)/,"'synthetic-worker'")
const { useCaptureImportPreview } = await import(dataURL(code))
const workers=[]
class FakeWorker {
 constructor(){this.terminated=false;workers.push(this)}
 postMessage(file){this.file=file}
 terminate(){this.terminated=true}
}
const renderer=createRenderer({createElement:()=>({}),createText:()=>({}),createComment:()=>({}),insert(){},remove(){},setText(){},setElementText(){},patchProp(){},parentNode(){return null},nextSibling(){return null}})
function mount(){workers.length=0;globalThis.Worker=FakeWorker;let api;const app=renderer.createApp({setup(){api=useCaptureImportPreview();return()=>h('div')}});app.mount({});return {api,close:()=>{app.unmount();delete globalThis.Worker}}}
test('only selected bounded files start worker; replacement and reset discard stale results',()=>{
 const view=mount()
 try{
  assert.equal(workers.length,0);view.api.select({size:8*1024*1024+1});assert.equal(workers.length,0);assert.match(view.api.error.value,/8MiB/)
  view.api.select({size:10});const first=workers[0];view.api.select({size:20});assert.equal(first.terminated,true)
  first.onmessage({data:{result:{kind:'environment',variables:{stale:'ignored'}}}});assert.equal(view.api.result.value,undefined)
  workers[1].onmessage({data:{result:{kind:'har',rows:[],total:0}}});assert.equal(workers[1].terminated,true);assert.equal(view.api.result.value.kind,'har')
  view.api.reset();assert.equal(view.api.result.value,undefined);assert.equal(view.api.loading.value,false)
 }finally{view.close()}
})
test('worker error, parse failure and unmount terminate without keeping stale data',()=>{
 const view=mount()
 view.api.select({size:1});workers[0].onerror();assert.match(view.api.error.value,/无法解析/);assert.equal(workers[0].terminated,true)
 view.api.select({size:1});workers[1].onmessage({data:{error:'invalid structure'}});assert.equal(view.api.error.value,'invalid structure')
 view.api.select({size:1});view.close();assert.equal(workers[2].terminated,true);workers[2].onmessage({data:{result:{kind:'har'}}});assert.equal(view.api.result.value,undefined)
})
test('three-second parsing deadline kills stalled worker and shows explicit error',async()=>{
 const view=mount()
 try{view.api.select({size:1});await new Promise(resolve=>setTimeout(resolve,3100));assert.equal(workers[0].terminated,true);assert.match(view.api.error.value,/3秒/);assert.equal(view.api.loading.value,false)}finally{view.close()}
})
