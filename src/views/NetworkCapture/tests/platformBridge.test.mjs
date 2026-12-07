import test from 'node:test'
import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import ts from 'typescript'
const code=ts.transpileModule(readFileSync(new URL('../../../features/captureBridge.ts',import.meta.url),'utf8'),{compilerOptions:{target:ts.ScriptTarget.ES2022,module:ts.ModuleKind.ESNext}}).outputText
const {makeCaptureCase,parseCaptureCase,makeCaptureEvidence,captureEvidenceText}=await import('data:text/javascript;base64,'+Buffer.from(code).toString('base64'))
const session='11111111-1111-4111-8111-111111111111',id='22222222-2222-4222-8222-222222222222'
const flow={id,kind:'http',method:'POST',url:'https://example.test/api?token=QUERYSECRET&lang=en',has_websocket:false,response_status:401,error:'ERRORSECRET',request_headers:[{name:'Content-Type',value:'application/json'},{name:'Authorization',value:'Bearer HEADERSECRET'},{name:'Cookie',value:'session=COOKIESECRET'},{name:'Host',value:'example.test'}],response_headers:[{name:'Set-Cookie',value:'response=RESPONSESECRET'}],request_body:{raw_bytes:40,state:'complete'},response_body:{state:'complete'}}
const preview={state:'complete',text:JSON.stringify({user:'BODYSECRET',nested:{count:17,flag:true},none:null})}
test('Case exports no captured values and uses runtime placeholders while preserving structure',()=>{
 const file=makeCaptureCase(session,flow,preview),serialized=JSON.stringify(file)
 for(const secret of ['QUERYSECRET','HEADERSECRET','COOKIESECRET','BODYSECRET','ERRORSECRET','RESPONSESECRET'])assert.equal(serialized.includes(secret),false)
 assert.equal(file.request.url.includes('{{capture_'),true);assert.equal(file.request.url.includes('%7B'),false)
 assert.equal(JSON.parse(file.request.headers).Host,undefined)
 const parsed=parseCaptureCase(serialized);assert.deepEqual(parsed,file);assert.equal(parsed.variables.length,8)
 const other=makeCaptureCase(session,{...flow,id:'33333333-3333-4333-8333-333333333333'},preview)
 assert.equal(other.variables.some(item=>file.variables.some(own=>own.name===item.name)),false)
})
test('non-JSON, incomplete, binary, streamed/WS and duplicate headers never silently become Cases',()=>{
 for(const source of [{...flow,kind:'tcp'},{...flow,has_websocket:true},{...flow,request_headers:[{name:'X-Test',value:'a'},{name:'x-test',value:'b'}]}])assert.throws(()=>makeCaptureCase(session,source,preview))
 for(const body of [undefined,{state:'complete',text:'not-json'},{state:'complete',text:'{}',truncated:true},{state:'complete',text:'',base64:'e30='}])assert.throws(()=>makeCaptureCase(session,flow,body))
 const get=makeCaptureCase(session,{...flow,method:'GET',request_body:{raw_bytes:0}},undefined);assert.equal(get.request.body,'')
})
test('edited imports reject absolute URLs, inline secrets, mismatched variable declarations and oversized content',()=>{
 const original=makeCaptureCase(session,flow,preview)
 for(const edit of [
  value=>value.request.url='https://attacker.example.test',
  value=>value.request.url='//attacker.example.test',
  value=>value.request.headers=JSON.stringify({Authorization:'INLINESECRET'}),
  value=>value.request.body='{"token":"INLINESECRET"}',
  value=>value.variables=[],
  value=>value.source.origin='https://user:private@example.test'
 ]){
  const value=structuredClone(original);edit(value);assert.throws(()=>parseCaptureCase(JSON.stringify(value)))
 }
 assert.throws(()=>parseCaptureCase(' '.repeat(128*1024+1)))
})
test('defect evidence only includes strict allowlisted values, ignores hostile extension text',()=>{
 const file=makeCaptureEvidence(session,flow),serialized=JSON.stringify(file)
 for(const secret of ['SECRET','example.test','token=','/api'])assert.equal(serialized.includes(secret),false)
 const text=captureEvidenceText(JSON.stringify({...file,arbitrary:'MALICIOUSSECRET',url:'https://private.example.test'}))
 assert.equal(text.includes('MALICIOUSSECRET'),false);assert.equal(text.includes('private.example.test'),false);assert.match(text,/401/)
 for(const edit of [{kind:'<script>'},{method:'SECRET'},{status:999},{flow_id:'untrusted'},{request_body_state:'SECRET'}])assert.throws(()=>captureEvidenceText(JSON.stringify({...file,...edit})))
})
