import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { webcrypto, createCipheriv } from 'node:crypto'
import ts from 'typescript'
const code = ts.transpileModule(readFileSync(new URL('../utils/bodyDecoder.ts',import.meta.url),'utf8'),{compilerOptions:{target:ts.ScriptTarget.ES2022,module:ts.ModuleKind.ESNext}}).outputText
const { CaptureDecoder, decodeBytes } = await import('data:text/javascript;base64,'+Buffer.from(code).toString('base64'))
const key = Buffer.from('000102030405060708090a0b0c0d0e0f','hex')
test('explicit Base64/Hex UTF-8, binary fallback, canonical validation and budgets',async()=>{
 const decoder=new CaptureDecoder(undefined)
 assert.equal((await decoder.decode({codec:'base64',source:Buffer.from('你好，世界').toString('base64')})).text,'你好，世界')
 assert.equal((await decoder.decode({codec:'hex',source:'68 65 6c 6c 6f'})).text,'hello')
 assert.equal((await decoder.decode({codec:'hex',source:'00ff01'})).view,'hex')
 for(const value of ['YQ','YR==','a===','SGVsbG8_'])assert.throws(()=>decodeBytes(value,'base64'))
 assert.throws(()=>decodeBytes('abc','hex'));assert.throws(()=>decodeBytes('gg','hex'))
 await assert.rejects(()=>decoder.decode({codec:'hex',source:'00'.repeat(65537)}))
 await assert.rejects(()=>decoder.decode({codec:'url',source:'中'.repeat(50000)}))
})
test('URL is one-pass plus-preserving, JSON unsafe integers rejected, raw input unchanged',async()=>{
 const decoder=new CaptureDecoder(undefined),source='%253Cscript%253E+a'
 assert.equal((await decoder.decode({codec:'url',source})).text,'%3Cscript%3E+a')
 await assert.rejects(()=>decoder.decode({codec:'url',source:'%FF'}))
 await assert.rejects(()=>decoder.decode({codec:'json',source:'{"id":9007199254740993}'}))
 const json='{"payload":"<script>throw 1</script>","nested":{"x":1}}'
 const formatted=await decoder.decode({codec:'json',source:json})
 assert.match(formatted.text,/<script>throw 1<\/script>/);assert.match(formatted.warning,/重复键/)
 const limited=await decoder.decode({codec:'url',source:'a'.repeat(70000)})
 assert.equal(limited.limited,true);assert.equal(limited.text.length,65536)
})
test('GCM authenticates with AAD and rejects tampering, key metadata never contains raw key',async()=>{
 const decoder=new CaptureDecoder(webcrypto.subtle),iv=Buffer.alloc(12,3),aad=Buffer.from('fixture-aad'),plain=Buffer.from('synthetic authenticated result')
 const cipher=createCipheriv('aes-128-gcm',key,iv);cipher.setAAD(aad)
 const encrypted=Buffer.concat([cipher.update(plain),cipher.final(),cipher.getAuthTag()])
 const ref=await decoder.add({value:key.toString('hex'),format:'hex',mode:'AES-GCM'})
 const input={codec:'aes',source:encrypted.toString('base64'),format:'base64',keyRef:ref.id,iv:iv.toString('hex'),aad:aad.toString('hex'),parameterFormat:'hex'}
 const result=await decoder.decode(input)
 assert.equal(result.text,plain.toString());assert.match(result.warning,/认证通过/)
 assert.equal(JSON.stringify(decoder.references()).includes(key.toString('hex')),false)
 encrypted[0]^=1;await assert.rejects(()=>decoder.decode({...input,source:encrypted.toString('base64')}),/解密失败/)
 await assert.rejects(()=>decoder.decode({...input,iv:'00'}),/12字节/)
 decoder.remove(ref.id);await assert.rejects(()=>decoder.decode(input),/不存在或已过期/)
})
test('CBC/PKCS7 matches independent Node cipher and explicitly does not authenticate',async()=>{
 const decoder=new CaptureDecoder(webcrypto.subtle),iv=Buffer.alloc(16,7)
 const cipher=createCipheriv('aes-128-cbc',key,iv),encrypted=Buffer.concat([cipher.update('synthetic CBC'),cipher.final()])
 const ref=await decoder.add({value:key.toString('base64'),format:'base64',mode:'AES-CBC'})
 const input={codec:'aes',source:encrypted.toString('hex'),format:'hex',keyRef:ref.id,iv:iv.toString('hex')}
 const result=await decoder.decode(input);assert.equal(result.text,'synthetic CBC');assert.match(result.warning,/不提供完整性/)
 await assert.rejects(()=>decoder.decode({...input,aad:'aa'}),/不支持AAD/)
 await assert.rejects(()=>decoder.decode({...input,source:'0001'}),/密文长度/)
})
test('nonextractable key import, exact expiry, bounded references and unsupported crypto are fail-closed',async()=>{
 let now=100,extractable
 const subtle={importKey(...args){extractable=args[3];return webcrypto.subtle.importKey(...args)},decrypt(...args){return webcrypto.subtle.decrypt(...args)}}
 const decoder=new CaptureDecoder(subtle,()=>now)
 for(let i=0;i<4;i++)await decoder.add({value:key.toString('hex'),format:'hex',mode:'AES-GCM'})
 assert.equal(extractable,false);assert.equal(decoder.references().length,4)
 await assert.rejects(()=>decoder.add({value:key.toString('hex'),format:'hex',mode:'AES-GCM'}),/最多4/)
 now+=300000;assert.deepEqual(decoder.references(),[])
 const ref=await decoder.add({value:key.toString('hex'),format:'hex',mode:'AES-GCM'});decoder.clear();assert.equal(decoder.references().length,0)
 await assert.rejects(()=>decoder.decode({codec:'aes',keyRef:ref.id,source:''}),/不存在或已过期/)
 await assert.rejects(()=>new CaptureDecoder(undefined).add({value:key.toString('hex'),format:'hex',mode:'AES-GCM'}),/安全上下文/)
 await assert.rejects(()=>decoder.add({value:'00',format:'hex',mode:'AES-GCM'}),/16、24或32/)
})

test('CTR matches independent Node cipher, requires explicit counter and never claims authentication',async()=>{
 const decoder=new CaptureDecoder(webcrypto.subtle),counter=Buffer.alloc(16,4),cipher=createCipheriv('aes-128-ctr',key,counter)
 const raw=Buffer.concat([cipher.update('synthetic CTR'),cipher.final()])
 const ref=await decoder.add({value:key.toString('hex'),format:'hex',mode:'AES-CTR'})
 const input={codec:'aes',keyRef:ref.id,source:raw.toString('hex'),format:'hex',iv:counter.toString('hex'),counterBits:128}
 assert.equal((await decoder.decode(input)).text,'synthetic CTR')
 assert.match((await decoder.decode(input)).warning,/不提供完整性/)
 for(const value of [0,129,1.5])await assert.rejects(()=>decoder.decode({...input,counterBits:value}))
 await assert.rejects(()=>decoder.decode({...input,iv:'00'}))
})
test('PBKDF2-SHA256 is explicit, nonextractable and bounded; nested JSON source uses RFC6901 own properties',async()=>{
 const {pbkdf2Sync}=await import('node:crypto'),password='synthetic-password',salt=Buffer.alloc(16,5),iv=Buffer.alloc(16,6)
 const derived=pbkdf2Sync(password,salt,10000,32,'sha256'),cipher=createCipheriv('aes-256-cbc',derived,iv),raw=Buffer.concat([cipher.update('derived fixture'),cipher.final()])
 const decoder=new CaptureDecoder(webcrypto.subtle),ref=await decoder.add({value:password,format:'hex',mode:'AES-CBC',derivation:{salt:salt.toString('hex'),iterations:10000,bits:256}})
 const source=JSON.stringify({data:{'cipher/text':raw.toString('base64')}})
 assert.equal((await decoder.decode({codec:'aes',source,sourcePath:'/data/cipher~1text',keyRef:ref.id,iv:iv.toString('hex')})).text,'derived fixture')
 assert.equal(JSON.stringify(decoder.references()).includes(password),false)
 for(const iterations of [9999,1000001,1.2])await assert.rejects(()=>decoder.add({value:password,format:'hex',mode:'AES-GCM',derivation:{salt:salt.toString('hex'),iterations,bits:256}}))
 for(const path of ['/missing','/constructor','/data','bad','/~2'])await assert.rejects(()=>decoder.decode({codec:'base64',source,sourcePath:path}))
})
