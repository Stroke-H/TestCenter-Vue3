import test from 'node:test'
import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import ts from 'typescript'
const code=ts.transpileModule(readFileSync(new URL('../utils/bodyDiff.ts',import.meta.url),'utf8'),{compilerOptions:{target:ts.ScriptTarget.ES2022,module:ts.ModuleKind.ESNext}}).outputText
const {compareBodyText:diff}=await import('data:text/javascript;base64,'+Buffer.from(code).toString('base64'))
test('JSON path detects nested change, missing and null independently',()=>{
 const result=diff('{"user":{"country":"US","removed":null}}','{"user":{"country":"IT"}}')
 assert.equal(result.mode,'JSON');assert.equal(result.rows.length,2)
 assert.ok(result.rows.some(row=>row.path==='/user/country'&&row.after==='"IT"'))
 assert.ok(result.rows.some(row=>row.path==='/user/removed'&&row.before==='null'))
})
test('JSON key order does not create semantic differences but raw inequality stays visible',()=>{
 const result=diff('{"a":1,"b":2}','{ "b":2, "a":1 }')
 assert.equal(result.rows.length,0);assert.equal(result.rawDifferent,true)
})
test('unsafe large integers fall back to raw lines rather than false equality',()=>{
 const result=diff('{"id":9007199254740992}','{"id":9007199254740993}')
 assert.equal(result.mode,'文本');assert.equal(result.rows.length,1)
})
test('plain text, empty content and exact equality are handled',()=>{
 assert.equal(diff('hello\none','hello\ntwo').rows[0].path,'第 2 行')
 assert.equal(diff('','a').rows.length,1)
 assert.equal(diff('','').rawDifferent,false)
})
test('row and recursion budgets are explicit',()=>{
 const a=JSON.stringify(Array.from({length:500},()=>1)),b=JSON.stringify(Array.from({length:500},()=>2))
 const result=diff(a,b);assert.equal(result.rows.length,200);assert.equal(result.limited,true)
 const nested=value=>'['.repeat(40)+value+']'.repeat(40)
 assert.equal(diff(nested('1'),nested('2')).limited,true)
})
test('JSON pointer escaping and prototype-like property names are literal data',()=>{
 const result=diff('{"a/b":1,"__proto__":1}','{"a/b":2,"__proto__":2}')
 assert.ok(result.rows.some(row=>row.path==='/a~1b'));assert.equal(result.rows.length,2)
})
