import type {CaptureDetail,CapturePreview} from '@/api/networkCapture'
export const captureBridgeLimit=128*1024
export interface CaptureCaseFile {
 schema:'testcenter.capture-case.v1';created_at:string
 source:{session_id:string;flow_id:string;origin:string}
 request:{name:string;method:'GET'|'POST'|'PUT'|'DELETE'|'PATCH';url:string;headers:string;body:string}
 variables:{name:string;location:string}[]
}
export interface CaptureEvidence {
 schema:'testcenter.capture-evidence.v1';captured_at:string;session_id:string;flow_id:string
 kind:string;method:string;status:number|null;request_header_count:number;response_header_count:number
 request_body_state:string;response_body_state:string;has_error:boolean
 redaction:'headers/query/body/url/error omitted'
}
const object=(value:unknown):value is Record<string,unknown>=>!!value&&typeof value==='object'&&!Array.isArray(value)
const uuid=/^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/
const encoder=new TextEncoder()
const reference=/^\{\{capture_[a-f0-9]{32}_[1-9][0-9]{0,2}\}\}$/
const omittedHeaders=new Set(['host','content-length','connection','proxy-authorization','proxy-connection','transfer-encoding','accept-encoding','te','trailer','upgrade','keep-alive'])
function boundedText(text:string){if(encoder.encode(text).length>captureBridgeLimit)throw new Error('联动文件最多128KiB')}
function sourceIDs(session:string,flow:string){if(!uuid.test(session)||!uuid.test(flow))throw new Error('来源会话/流量编号格式无效')}
export function makeCaptureCase(session:string,flow:CaptureDetail,preview?:CapturePreview):CaptureCaseFile{
 sourceIDs(session,flow.id)
 if(flow.kind!=='http'||flow.has_websocket||!['GET','POST','PUT','DELETE','PATCH'].includes(flow.method))throw new Error('仅支持五种常用方法的普通HTTP，不导入WS/流式协议')
 const target=new URL(flow.url)
 if(!['http:','https:'].includes(target.protocol)||target.username||target.password||target.hash)throw new Error('URL格式不支持')
 if(flow.breakpoint?.state==='paused')throw new Error('断点暂停中的请求不能导出Case')
 if(flow.method==='GET' && (flow.request_body?.raw_bytes??0)>0)throw new Error('GET携带正文无法由当前Case等价执行，不自动丢弃正文')
 if(flow.method!=='GET' && flow.request_body?.raw_bytes===0)throw new Error('当前执行器会将非GET空正文转为JSON对象，不能等价导入')
 if((flow.request_headers?.length||0)>100)throw new Error('请求头超过当前Case合同100项')
 const variables:CaptureCaseFile['variables']=[]
 const variable=(location:string)=>{
  if(variables.length>=128)throw new Error('待填写变量超过128个，请手动拆分请求')
  const name='capture_'+flow.id.split('-').join('')+'_'+(variables.length+1);variables.push({name,location:location.slice(0,256)});return '{{'+name+'}}'
 }
 const query:string[]=[]
 target.searchParams.forEach((_value,key)=>query.push(encodeURIComponent(key)+'='+variable('query/'+key)))
 const url=target.pathname+(query.length?'?'+query.join('&'):'')
 if(url.length>8192)throw new Error('请求路径超过8KiB')
 const headers:Record<string,string>=Object.create(null),seen=new Set<string>()
 for(const header of flow.request_headers||[]){
  const key=header.name.toLowerCase()
  if(omittedHeaders.has(key))continue
  if(seen.has(key))throw new Error('存在重复请求头，不能无损转为单值Case；请人工整理')
  seen.add(key)
  headers[header.name]=key==='content-type'&&/^application\/json(?:;\s*charset=utf-8)?$/i.test(header.value)?header.value:variable('header/'+header.name)
 }
 let body=''
 if((flow.request_body?.raw_bytes??-1)!==0){
  if(!preview||preview.state!=='complete'||preview.truncated||preview.base64)throw new Error('需完整UTF-8 JSON正文；二进制、缺失或截断不能导入')
  let value:unknown
  try{value=JSON.parse(preview.text)}catch{throw new Error('当前Case只支持JSON正文，未自动转换文本/表单')}
  let nodes=0
  const redact=(value:unknown,path:string,depth=0):unknown=>{
   if(++nodes>2000||depth>24)throw new Error('JSON结构过大或过深')
   if(Array.isArray(value))return value.map((item,index)=>redact(item,path+'/'+index,depth+1))
   if(object(value)){const result:Record<string,unknown>=Object.create(null);for(const[key,item]of Object.entries(value))result[key]=redact(item,path+'/'+key,depth+1);return result}
   return variable(path)
  }
  body=JSON.stringify(redact(value,'body'),null,2)
 }
 const result:CaptureCaseFile={schema:'testcenter.capture-case.v1',created_at:new Date().toISOString(),source:{session_id:session,flow_id:flow.id,origin:target.origin},request:{name:'抓包请求',method:flow.method as CaptureCaseFile['request']['method'],url,headers:JSON.stringify(headers,null,2),body},variables}
 boundedText(JSON.stringify(result));return result
}
export function parseCaptureCase(text:string):CaptureCaseFile{
 boundedText(text)
 const value:unknown=JSON.parse(text)
 if(!object(value)||value.schema!=='testcenter.capture-case.v1'||!object(value.source)||!object(value.request)||!Array.isArray(value.variables))throw new Error('不是受支持的抓包Case文件')
 const request=value.request
 sourceIDs(String(value.source.session_id),String(value.source.flow_id))
 const origin=new URL(String(value.source.origin))
 if(!['http:','https:'].includes(origin.protocol)||origin.username||origin.password||origin.origin!==value.source.origin)throw new Error('来源地址无效')
 if(typeof request.name!=='string'||!request.name.trim()||request.name.length>60||!['GET','POST','PUT','DELETE','PATCH'].includes(String(request.method))||typeof request.url!=='string'||!request.url.startsWith('/')||request.url.startsWith('//')||request.url.includes('#')||/[\x00-\x20\\]/.test(request.url)||request.url.length>8192)throw new Error('Case名称、方法或相对路径无效')
 if(typeof request.headers!=='string'||typeof request.body!=='string'||value.variables.length>128)throw new Error('Case字段格式不正确')
 const headers:unknown=JSON.parse(request.headers)
 if(!object(headers)||Object.keys(headers).length>100)throw new Error('请求头格式无效')
 if((request.method==='GET' && request.body) || (request.method!=='GET' && !request.body))throw new Error('当前Case合同仅支持GET空正文或其他方法JSON正文')
 const used=new Set<string>(),seenHeaders=new Set<string>()
 const checkValue=(value:unknown,depth=0)=>{
  if(depth>24)throw new Error('正文过深')
  if(typeof value==='string'&&reference.test(value)){used.add(value.slice(2,-2));return}
  if(Array.isArray(value)){value.forEach(item=>checkValue(item,depth+1));return}
  if(object(value)){Object.values(value).forEach(item=>checkValue(item,depth+1));return}
  throw new Error('文件仍含非变量化正文，请重新从抓包页生成')
 }
 for(const[key,item]of Object.entries(headers)){
  if(seenHeaders.has(key.toLowerCase()))throw new Error('重复请求头不支持等价导入')
  seenHeaders.add(key.toLowerCase())
  if(!/^[!#$%&'*+.^_`|~a-zA-Z0-9-]+$/.test(key)||omittedHeaders.has(key.toLowerCase())||typeof item!=='string')throw new Error('请求头不符合导入合同')
  if(key.toLowerCase()==='content-type'&&/^application\/json(?:;\s*charset=utf-8)?$/i.test(item))continue
  checkValue(item)
 }
 if(request.body)checkValue(JSON.parse(request.body))
 const query=request.url.split('?').slice(1).join('?')
 if(query)for(const part of query.split('&'))checkValue(part.slice(part.indexOf('=')+1))
 const declared=new Set<string>()
 for(const item of value.variables){
  if(!object(item)||typeof item.name!=='string'||!/^capture_[a-f0-9]{32}_[1-9][0-9]{0,2}$/.test(item.name)||!item.name.startsWith('capture_'+String(value.source.flow_id).split('-').join('')+'_')||declared.has(item.name)||typeof item.location!=='string'||item.location.length>256)throw new Error('变量清单无效')
  declared.add(item.name)
 }
 if([...used].some(name=>!declared.has(name))||declared.size!==used.size)throw new Error('变量清单与请求不一致')
 return {schema:'testcenter.capture-case.v1',created_at:String(value.created_at||''),source:{session_id:String(value.source.session_id),flow_id:String(value.source.flow_id),origin:origin.origin},request:{name:request.name.trim(),method:request.method as CaptureCaseFile['request']['method'],url:request.url,headers:request.headers,body:request.body},variables:value.variables as CaptureCaseFile['variables']}
}
export function makeCaptureEvidence(session:string,flow:CaptureDetail):CaptureEvidence{
 sourceIDs(session,flow.id)
 return {schema:'testcenter.capture-evidence.v1',captured_at:new Date().toISOString(),session_id:session,flow_id:flow.id,kind:flow.kind,method:['GET','POST','PUT','DELETE','PATCH','HEAD','OPTIONS'].includes(flow.method)?flow.method:'OTHER',status:flow.response_status??null,request_header_count:flow.request_headers?.length||0,response_header_count:flow.response_headers?.length||0,request_body_state:flow.request_body?.state||'unavailable',response_body_state:flow.response_body?.state||'unavailable',has_error:!!flow.error,redaction:'headers/query/body/url/error omitted'}
}
export function captureEvidenceText(text:string):string{
 boundedText(text);const value:unknown=JSON.parse(text)
 if(!object(value)||value.schema!=='testcenter.capture-evidence.v1'||value.redaction!=='headers/query/body/url/error omitted')throw new Error('不是受支持的脱敏证据文件')
 sourceIDs(String(value.session_id),String(value.flow_id))
 const states=['complete','truncated','streamed','not_recorded','unavailable']
 if(!['http','tcp','udp'].includes(String(value.kind))||!['GET','POST','PUT','DELETE','PATCH','HEAD','OPTIONS','OTHER'].includes(String(value.method))||!states.includes(String(value.request_body_state))||!states.includes(String(value.response_body_state))||typeof value.has_error!=='boolean'||(value.status!==null&&(!Number.isInteger(value.status)||Number(value.status)<100||Number(value.status)>599)))throw new Error('证据字段不合法')
 for(const key of ['request_header_count','response_header_count'])if(!Number.isInteger(value[key])||Number(value[key])<0||Number(value[key])>256)throw new Error('证据计数不合法')
 // Construct allowlisted text instead of copying untrusted JSON/extensions.
 return ['[抓包脱敏证据 · 非签名快照]','会话：'+value.session_id,'流量：'+value.flow_id,'协议/方法：'+value.kind+' / '+value.method,'状态：'+(value.status??'无响应'),'请求头/响应头数量：'+value.request_header_count+' / '+value.response_header_count,'正文保存状态：'+value.request_body_state+' / '+value.response_body_state,'存在连接错误：'+(value.has_error?'是':'否'),'已省略URL、查询值、请求头值、正文及原始错误信息；请人工补充复现步骤。'].join('\n')
}
