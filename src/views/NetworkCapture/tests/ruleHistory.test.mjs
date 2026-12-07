import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import ts from 'typescript'
const source=readFileSync(new URL('../utils/ruleHistory.ts',import.meta.url),'utf8')
const code=ts.transpileModule(source,{compilerOptions:{target:ts.ScriptTarget.ES2022,module:ts.ModuleKind.ESNext}}).outputText
const {compareRuleDocuments}=await import('data:text/javascript;base64,'+Buffer.from(code).toString('base64'))
const fixture=()=>({revision:1,variables:{region:'fixture'},rules:[{id:'one',kind:'header',enabled:true,phase:'request',dialect:'mitmproxy',filter:'~http',name:'X-Fixture',value:'one'}]})
test('revision alone is not a configuration difference',()=>{
 const a=fixture(),b=fixture();b.revision=5
 assert.deepEqual(compareRuleDocuments(a,b),[])
})
test('detects changed values, removed variables and new rules without mutating source',()=>{
 const a=fixture(),b=fixture();delete b.variables.region;b.variables.extra='fixture';b.rules[0].value='two';b.rules.push({...b.rules[0],id:'two'})
 const before=JSON.stringify([a,b]);const rows=compareRuleDocuments(a,b)
 assert.ok(rows.some(x=>x.field==='规则 one / value' && x.after==='two'))
 assert.ok(rows.some(x=>x.field==='变量 / region' && x.after==='（不存在）'))
 assert.ok(rows.some(x=>x.field==='规则 two / kind'))
 assert.equal(JSON.stringify([a,b]),before)
})
test('rule order is a semantic change',()=>{
 const a=fixture();a.rules.push({...a.rules[0],id:'two'})
 const b=structuredClone(a);b.rules.reverse()
 assert.equal(compareRuleDocuments(a,b).length,1)
 assert.equal(compareRuleDocuments(a,b)[0].field,'规则顺序')
})
test('object insertion order does not cause false differences',()=>{
 const a=fixture(),b=fixture();b.rules=[Object.fromEntries(Object.entries(b.rules[0]).reverse())]
 assert.deepEqual(compareRuleDocuments(a,b),[])
})
test('empty string is different from a missing variable',()=>{
 const a={revision:1,rules:[],variables:{}},b={revision:2,rules:[],variables:{empty:''}}
 const rows=compareRuleDocuments(a,b)
 assert.equal(rows.length,1);assert.equal(rows[0].after,'')
})
test('literal display marker is not treated as a missing value',()=>{
 const a={revision:1,rules:[],variables:{}},b={revision:2,rules:[],variables:{literal:'（不存在）'}}
 assert.equal(compareRuleDocuments(a,b).length,1)
})
