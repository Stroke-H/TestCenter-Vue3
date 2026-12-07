import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import ts from 'typescript'
const dataURL = value => 'data:text/javascript;base64,'+Buffer.from(value).toString('base64')
const options={compilerOptions:{target:ts.ScriptTarget.ES2022,module:ts.ModuleKind.ESNext}}
const adapter=dataURL(ts.transpileModule(readFileSync(new URL('../utils/proxyPinImport.ts',import.meta.url),'utf8'),options).outputText)
const source = readFileSync(new URL('../utils/importPreview.ts', import.meta.url), 'utf8').replace("'./proxyPinImport'",JSON.stringify(adapter))
const code = ts.transpileModule(source, { compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.ESNext } }).outputText
const { parseCaptureImport, validateImportedVariables } = await import('data:text/javascript;base64,' + Buffer.from(code).toString('base64'))
const har = entries => JSON.stringify({ log: { version: '1.2', entries } })
const entry = { request: { method: 'GET', url: 'https://user:secret@example.test/path?token=hidden#private' }, response: { status: 200, bodySize: 12, content: { text: 'not-rendered' } } }
test('HAR preview hides authentication/query/fragment and never retains body/headers', () => {
 const result = parseCaptureImport(har([entry]))
 assert.equal(result.kind, 'har'); assert.equal(result.rows.length, 1)
 assert.equal(result.rows[0].url, 'https://example.test/path?[查询参数已隐藏]')
 for (const secret of ['secret', 'token=', '#private', 'not-rendered']) assert.equal(JSON.stringify(result).includes(secret), false)
 assert.match(result.warnings.join(' '), /不重放/)
})
test('invalid entries reported separately, unknown values remain unknown', () => {
 const result = parseCaptureImport(har([entry, { request: { method: 'GET', url: 'javascript:alert(1)' }, response: {} }, {}, { request: { method: 'POST', url: 'http://example.test' }, response: { status: -1, bodySize: -1 } }]))
 assert.equal(result.total, 4); assert.equal(result.invalid, 2); assert.equal(result.rows.length, 2)
 assert.equal(result.rows[1].status, null); assert.equal(result.rows[1].bodyBytes, null)
})
test('strict environment shapes and byte limits reject unsafe or unsupported data', () => {
 assert.equal(parseCaptureImport('{"variables":{"base_url":"https://example.test"}}').variables.base_url, 'https://example.test')
 assert.equal(parseCaptureImport('{"base_url":"https://example.test"}').kind, 'environment')
 for (const text of ['[]', 'bad', '{"rules":[]}', '{"variables":{},"scripts":[]}', '{"__proto__":"bad"}', '{"constructor":"bad"}', '{"1bad":"x"}', '{"count":3}']) assert.throws(() => parseCaptureImport(text))
 assert.throws(() => validateImportedVariables({ value: '中'.repeat(3000) }))
 assert.throws(() => validateImportedVariables(Object.fromEntries(Array.from({length:33}, (_,i)=>['var_'+i,'x']))))
 assert.throws(() => validateImportedVariables(Object.fromEntries(Array.from({length:9}, (_,i)=>['var_'+i,'x'.repeat(8192)]))))
})
test('HAR version/count/size are bounded and untrusted HTML remains only text', () => {
 assert.throws(() => parseCaptureImport('{"log":{"version":"1.1","entries":[]}}'))
 assert.throws(() => parseCaptureImport(har(Array(5001).fill(entry))))
 assert.throws(() => parseCaptureImport(' '.repeat(8*1024*1024+1)))
 const result = parseCaptureImport('{"value":"<script>throw 1</script>"}')
 assert.equal(result.variables.value, '<script>throw 1</script>')
})

test('ProxyPin environments merge global and active, ignore disabled and inactive explicitly',()=>{
 const result=parseCaptureImport(JSON.stringify({enabled:true,activeId:'prod',environments:[
 {id:'global',isGlobal:true,variables:[{key:'keep',value:'yes',enabled:true},{key:'replace',value:'old',enabled:true}]},
 {id:'prod',isGlobal:false,variables:[{key:'replace',value:'new',enabled:true},{key:'skip',value:'secret',enabled:false}]},
 {id:'test',isGlobal:false,variables:[{key:'other',value:'not-applied',enabled:true}]}
 ]}))
 assert.equal(result.kind,'environment');assert.deepEqual({...result.variables},{keep:'yes',replace:'new'});assert.match(result.warnings.join(' '),/未带入：1个/)
 assert.throws(()=>parseCaptureImport(JSON.stringify({enabled:true,activeId:'missing',environments:[]})))
})
test('ProxyPin rules are a conservative atomic preview, first-match exclusions and source text remain data',()=>{
 const item={enabled:true,type:'replaceResponseBody',values:{body:'<script>not-executed</script>',bodyType:'text'}}
 const source={enabled:true,rules:[{enabled:true,type:'responseReplace',url:'https://example.test/*',items:[item]},{enabled:true,type:'responseReplace',url:'https://example.test/api',items:[item]}]}
 const result=parseCaptureImport(JSON.stringify(source))
 assert.equal(result.kind,'proxy-rules');assert.equal(result.unsupported.length,0);assert.equal(result.rules.length,2)
 assert.match(result.rules[1].filter,/!\(/);assert.match(result.rules[0].value,/not-executed/)
 const unsupported=parseCaptureImport(JSON.stringify({enabled:true,rules:[{enabled:true,type:'responseReplace',url:'https://example.test/*',rewritePath:'/private/not-read'}]}))
 assert.equal(unsupported.unsupported.length,1);assert.equal(unsupported.rules.length,0)
 const dynamic=parseCaptureImport(JSON.stringify({enabled:true,rules:[{...source.rules[0],items:[{...item,values:{body:'{{$timestamp}}'}}]}]}))
 assert.equal(dynamic.unsupported.length,1)
})
