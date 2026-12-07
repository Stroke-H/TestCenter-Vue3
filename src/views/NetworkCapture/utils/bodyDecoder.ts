export type CaptureCodec = 'base64' | 'hex' | 'url' | 'json' | 'aes'
export type CaptureByteFormat = 'hex' | 'base64'
export type CaptureAesMode = 'AES-GCM' | 'AES-CBC' | 'AES-CTR'
export interface CaptureDecodedBody { text: string; view: 'utf8' | 'hex'; bytes: number; limited: boolean; warning: string }
export interface CaptureDecodeInput {
 codec: CaptureCodec; source: string; format?: CaptureByteFormat; keyRef?: string
 iv?: string; parameterFormat?: CaptureByteFormat; aad?: string; counterBits?:number; sourcePath?:string
}
export interface CaptureDecoderKeyInput { value: string; format: CaptureByteFormat; mode: CaptureAesMode; derivation?:{salt:string;iterations:number;bits:128|192|256} }
export interface CaptureDecoderKeyRef { id: string; mode: CaptureAesMode; bits: number; expires: number }
export const maxDecodeInput = 128 * 1024
const maxBytes = 64 * 1024
const encoder = new TextEncoder()
export function selectDecoderSource(source:string,path=''):string{
 if(!path)return source
 if(path.length>256 || !path.startsWith('/') || path.split('/').length>33 || /~(?![01])/.test(path))throw new Error('字段路径需为最多32层的JSON Pointer，例如/data/ciphertext')
 let value:unknown
 try{value=JSON.parse(source)}catch{throw new Error('取字段前输入必须是有效JSON')}
 for(const part of path.slice(1).split('/')){
  const key=part.replace(/~1/g,'/').replace(/~0/g,'~')
  if(!value || typeof value!=='object' || !Object.prototype.hasOwnProperty.call(value,key))throw new Error('未找到指定JSON字段')
  value=(value as Record<string,unknown>)[key]
 }
 if(typeof value!=='string')throw new Error('指定字段必须是字符串，不自动转换或猜测封装')
 return value
}
export function decodeBytes(value: string, format: CaptureByteFormat, max = maxBytes): Uint8Array<ArrayBuffer> {
 if (typeof value !== 'string' || value.length > maxDecodeInput) throw new Error('输入不能超过128KiB')
 let data: Uint8Array<ArrayBuffer>
 if (format === 'hex') {
  const text = value.replace(/\s/g, '')
  if (text.length % 2 || !/^[a-fA-F0-9]*$/.test(text)) throw new Error('Hex需为偶数位十六进制字符，可包含空白')
  data = new Uint8Array(text.length / 2)
  for (let index = 0; index < data.length; index++) data[index] = parseInt(text.slice(index * 2, index * 2 + 2), 16)
 } else if (format === 'base64') {
  const text = value.replace(/\s/g, '')
  if (text.length % 4 || !/^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$/.test(text)) throw new Error('Base64需为标准带填充格式，不自动猜测Base64URL')
  const binary = atob(text)
  if (btoa(binary) !== text) throw new Error('Base64填充位无效')
  data = new Uint8Array(binary.length)
  for (let index = 0; index < binary.length; index++) data[index] = binary.charCodeAt(index)
 } else throw new Error('不支持的字节编码')
 if (data.length > max) throw new Error('解码数据超出大小限制')
 return data
}
function displayBytes(data: Uint8Array, warning = ''): CaptureDecodedBody {
 let text: string, view: 'utf8' | 'hex' = 'utf8'
 try {
  text = new TextDecoder('utf-8', { fatal: true }).decode(data)
  if (/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f]/.test(text)) throw new Error('binary controls')
 }
 catch { text = Array.from(data, value => value.toString(16).padStart(2, '0')).join(' '); view = 'hex' }
 return { text: text.slice(0, maxBytes), view, bytes: data.length, limited: text.length > maxBytes, warning }
}
export class CaptureDecoder {
 private keys = new Map<string, { meta: CaptureDecoderKeyRef; key: CryptoKey }>()
 private serial = 0
 private subtle: SubtleCrypto | undefined
 private now: () => number
 constructor(subtle: SubtleCrypto | undefined, now: () => number = Date.now) { this.subtle = subtle; this.now = now }
 references(): CaptureDecoderKeyRef[] {
  for (const [id, item] of this.keys) if (item.meta.expires <= this.now()) this.keys.delete(id)
  return Array.from(this.keys.values(), item => ({ ...item.meta }))
 }
 clear() { this.keys.clear() }
 remove(id: string) { this.keys.delete(id) }
 async add(input: CaptureDecoderKeyInput): Promise<CaptureDecoderKeyRef> {
  this.references()
  if (!this.subtle) throw new Error('AES需要浏览器安全上下文和Web Crypto；当前入口不支持，不会上传密钥作为降级')
  if (this.keys.size >= 4) throw new Error('当前解码窗口最多4个临时密钥，请先移除')
  if (!input || !['AES-GCM', 'AES-CBC','AES-CTR'].includes(input.mode) || typeof input.value !== 'string' || input.value.length > (input.derivation?1024:256)) throw new Error('密钥格式或算法不合法')
  const raw = input.derivation?encoder.encode(input.value):decodeBytes(input.value, input.format, 32)
  let salt:Uint8Array<ArrayBuffer>|undefined
  try {
   let bits=raw.length*8,key:CryptoKey
   if(input.derivation){
    const options=input.derivation
    if(!raw.length || ![128,192,256].includes(options.bits) || !Number.isInteger(options.iterations) || options.iterations<10000 || options.iterations>1000000)throw new Error('PBKDF2需非空密码、128/192/256位与10000～1000000次迭代')
    salt=decodeBytes(options.salt,input.format,64)
    if(salt.length<8)throw new Error('PBKDF2 Salt需为8～64字节；请按实际协议填写')
    const password=await this.subtle.importKey('raw',raw,'PBKDF2',false,['deriveKey'])
    bits=options.bits
    key=await this.subtle.deriveKey({name:'PBKDF2',salt,iterations:options.iterations,hash:'SHA-256'},password,{name:input.mode,length:bits},false,['decrypt'])
   }else{
    if (![16, 24, 32].includes(raw.length)) throw new Error('AES密钥必须是16、24或32字节，不将密码自动当作密钥')
    key=await this.subtle.importKey('raw', raw, { name: input.mode }, false, ['decrypt'])
   }
   const meta = { id: 'local-key-' + (++this.serial), mode: input.mode, bits, expires: this.now() + 5 * 60 * 1000 }
   this.keys.set(meta.id, { meta, key }); return { ...meta }
  } finally { raw.fill(0);salt?.fill(0) }
 }
 async decode(input: CaptureDecodeInput): Promise<CaptureDecodedBody> {
  this.references()
  if (!input || typeof input.source !== 'string' || encoder.encode(input.source).length > maxDecodeInput) throw new Error('输入不能超过128KiB')
  input={...input,source:selectDecoderSource(input.source,input.sourcePath)}
  if (input.codec === 'base64' || input.codec === 'hex') return displayBytes(decodeBytes(input.source, input.codec))
  if (input.codec === 'url') {
   let text: string
   try { text = decodeURIComponent(input.source) } catch { throw new Error('URL编码不是有效的百分号编码/UTF-8；不会自动将+替换为空格') }
   return displayBytes(encoder.encode(text), '仅解码一次，+保持原样；不是HTML表单解码。')
  }
  if (input.codec === 'json') {
   let text: string
   try {
    const data = JSON.parse(input.source, (_key, value) => {
     if (typeof value === 'number' && (!Number.isFinite(value) || (Number.isInteger(value) && !Number.isSafeInteger(value)))) throw new Error('unsafe number')
     return value
    })
    text = JSON.stringify(data, null, 2)
   } catch { throw new Error('JSON无效、嵌套过深或包含不安全大整数；请以原文为准') }
   return displayBytes(encoder.encode(text), '格式化视图可能归一化数字、键顺序与重复键；原始正文始终保留。')
  }
  if (input.codec !== 'aes') throw new Error('不支持的解码方式')
  const entry = this.keys.get(input.keyRef || '')
  if (!entry || !this.subtle) throw new Error('临时密钥不存在或已过期，请重新添加')
  const ciphertext = decodeBytes(input.source, input.format || 'base64')
  const iv = decodeBytes(input.iv || '', input.parameterFormat || 'hex', 16)
  const aad = decodeBytes(input.aad || '', input.parameterFormat || 'hex', 4096)
  const mode = entry.meta.mode
  if ((mode === 'AES-GCM' && iv.length !== 12) || (mode !== 'AES-GCM' && iv.length !== 16)) throw new Error('GCM当前要求12字节Nonce；CBC/CTR要求16字节IV或Counter')
  if ((mode === 'AES-GCM' && ciphertext.length < 16) || (mode === 'AES-CBC' && (!ciphertext.length || ciphertext.length % 16))) throw new Error('密文长度不合法：GCM需包含末尾16字节Tag；CBC需为16字节倍数')
  if (mode !== 'AES-GCM' && aad.length) throw new Error('CBC/CTR不支持AAD，请清空')
  const counterBits=input.counterBits??64
  if(mode==='AES-CTR' && (!Number.isInteger(counterBits) || counterBits<1 || counterBits>128 || (counterBits<13 && Math.ceil(ciphertext.length/16)>2**counterBits)))throw new Error('CTR计数位需为1～128，且足以容纳密文块数量')
  try {
   const algorithm=mode==='AES-GCM'?{name:mode,iv,additionalData:aad,tagLength:128}:mode==='AES-CTR'?{name:mode,counter:iv,length:counterBits}:{name:mode,iv}
   const result = await this.subtle.decrypt(algorithm, entry.key, ciphertext)
   return displayBytes(new Uint8Array(result), mode === 'AES-CBC' ? 'CBC/PKCS#7不提供完整性认证：解密成功不代表密钥或内容一定正确。' : mode==='AES-CTR' ? 'CTR不提供完整性认证：解密成功不代表密钥或内容一定正确。' : 'GCM认证通过；仅显示解密结果，不改变原始流量。')
  } catch { throw new Error('解密失败，请核对密钥、编码、IV/Nonce、AAD及Tag或PKCS#7填充；未改动原始流量') }
 }
}
