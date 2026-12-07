import test from 'node:test'
import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import {createRenderer,h,shallowRef} from 'vue'
import ts from 'typescript'
const pending=[],workers=[],mockKey=Symbol.for('testcenter.capture.decoder.lifecycle')
globalThis[mockKey]={body:(session,flow,side,signal)=>new Promise((resolve,reject)=>pending.push({session,flow,side,signal,resolve,reject}))}
const dataURL=value=>'data:text/javascript;base64,'+Buffer.from(value).toString('base64')
const api=dataURL("export const captureApi=globalThis[Symbol.for('testcenter.capture.decoder.lifecycle')]")
const code=ts.transpileModule(readFileSync(new URL('../composables/useCaptureDecoder.ts',import.meta.url),'utf8'),{compilerOptions:{target:ts.ScriptTarget.ES2022,module:ts.ModuleKind.ESNext}}).outputText
 .replace(/from ['"]vue['"]/g,`from '${import.meta.resolve('vue')}'`).replace(/from ['"]@\/api\/networkCapture['"]/g,`from '${api}'`).replace(/new URL\([^\n]+import.meta.url\)/,"'synthetic-decoder-worker'")
const {useCaptureDecoder}=await import(dataURL(code))
class FakeWorker {constructor(){this.terminated=false;workers.push(this)}postMessage(message){this.last=message}terminate(){this.terminated=true}}
const renderer=createRenderer({createElement:()=>({}),createText:()=>({}),createComment:()=>({}),insert(){},remove(){},setText(){},setElementText(){},patchProp(){},parentNode(){return null},nextSibling(){return null}})
function mount(){pending.length=0;workers.length=0;globalThis.Worker=FakeWorker;const context=shallowRef({sessionID:'one',flowID:'flow',side:'request'});let api;const app=renderer.createApp({setup(){api=useCaptureDecoder(()=>context.value);return()=>h('div')}});app.mount({});return {api,context,close(){app.unmount();delete globalThis.Worker}}}
test('body is on-demand and context switch discards late data and errors',async()=>{
 const view=mount()
 try{
  assert.equal(pending.length,0);const load=view.api.loadBody();view.context.value={...view.context.value,sessionID:'two'}
  assert.equal(pending[0].signal.aborted,true);pending[0].resolve({state:'complete',text:'stale'});await load;assert.equal(view.api.source.value,'');assert.equal(view.api.bodyLoaded.value,false)
  const late=view.api.loadBody();view.context.value={...view.context.value,side:'response'};pending[1].reject(new Error('late error'));await late;assert.equal(view.api.error.value,'')
 }finally{view.close()}
})
test('missing/truncated bodies rejected; binary input retains explicit Base64 source',async()=>{
 const view=mount()
 try{
  let load=view.api.loadBody();pending[0].resolve({state:'complete',text:'partial',truncated:true});await load;assert.equal(view.api.bodyLoaded.value,false);assert.match(view.api.error.value,/截断/)
  load=view.api.loadBody();pending[1].resolve({state:'complete',text:'',base64:'AAE='});await load;assert.equal(view.api.source.value,'AAE=');assert.match(view.api.sourceEncoding.value,/Base64/)
 }finally{view.close()}
})
test('worker is bounded single-flight, only key refs returned, reload/unmount erase local state',async()=>{
 const view=mount()
 const load=view.api.loadBody();pending[0].resolve({state:'complete',text:'YQ=='});await load
 view.api.decode({codec:'base64'});const worker=workers[0],message=worker.last
 assert.equal(message.payload.source,'YQ==');view.api.decode({codec:'hex'});assert.equal(worker.last,message)
 worker.onmessage({data:{id:message.id,result:{text:'a'},keys:[{id:'ref',bits:128}]}});assert.equal(view.api.result.value.text,'a')
 view.api.addKey({value:'synthetic-local',format:'hex',mode:'AES-GCM'});const stale=worker.last;view.close();assert.equal(worker.terminated,true);assert.deepEqual(view.api.keys.value,[])
 worker.onmessage({data:{id:stale.id,result:{text:'late'},keys:[{id:'stale'}]}});assert.equal(view.api.result.value,undefined)
})
test('timeout terminates worker and clears references without a network fallback',async()=>{
 const view=mount()
 try{
  const load=view.api.loadBody();pending[0].resolve({state:'complete',text:'YQ=='});await load
  view.api.addKey({value:'synthetic',format:'hex',mode:'AES-GCM'});workers[0].onmessage({data:{id:workers[0].last.id,keys:[{id:'ref'}]}})
  view.api.decode({codec:'base64'});await new Promise(resolve=>setTimeout(resolve,3100))
  assert.equal(workers[0].terminated,true);assert.match(view.api.error.value,/3秒/);assert.deepEqual(view.api.keys.value,[]);assert.equal(pending.length,1)
 }finally{view.close()}
})
