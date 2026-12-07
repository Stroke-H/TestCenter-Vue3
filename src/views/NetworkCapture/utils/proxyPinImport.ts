// TestCenter's own conservative adapter for ProxyPin JSON contracts.
// Source contract: wanghongenpin/proxypin d547b85e73c6a60c1223dc625ec9b1a0eece7058.
// No upstream Dart code, remote scripts or file paths are executed.
import type { CaptureRule } from '../debugTypes'
const object=(v:unknown):v is Record<string,unknown>=>!!v && typeof v==='object' && !Array.isArray(v)
export interface ProxyPinPreview {kind:'proxy-rules';rules:CaptureRule[];unsupported:string[];warnings:string[];total:number}
function filter(pattern:unknown):string{
 if(typeof pattern!=='string' || !pattern || pattern.length>120 || !/^[a-zA-Z0-9:/._*?%=&~-]+$/.test(pattern))throw new Error('URL模式超出可等价转换的简单子集')
 const regex=pattern.split('*').join('.*').replace('?',String.fromCharCode(92)+'?')
 return '~u '+JSON.stringify(regex)
}
const literal=(v:unknown)=>JSON.stringify(v)
function operations(rule:Record<string,unknown>):string{
 if(!Array.isArray(rule.items))throw new Error('仅含rewritePath的导出缺少内嵌items，不读取外部文件')
 const phase=rule.type==='requestReplace' || rule.type==='requestUpdate'?'request':rule.type==='responseReplace' || rule.type==='responseUpdate'?'response':null
 if(!phase)throw new Error('redirect暂不转换，需人工配置Map Remote')
 if(rule.method)throw new Error('带method过滤的规则需人工确认源端调用语义')
 const parts:string[]=[]
 for(const raw of rule.items){
  if(!object(raw) || typeof raw.enabled!=='boolean')throw new Error('items格式无效')
  if(!raw.enabled)continue
  if(!object(raw.values))throw new Error('values格式无效')
  const v=raw.values
  if(JSON.stringify(v).includes('{{'))throw new Error('动态或模板变量需人工确认后配置')
  const bodyType=phase==='request'?'replaceRequestBody':'replaceResponseBody'
  const headerType=phase==='request'?'replaceRequestHeader':'replaceResponseHeader'
  if(raw.type===bodyType && rule.type===(phase==='request'?'requestReplace':'responseReplace')){
   if(v.bodyType==='file' || v.bodyFile || typeof v.body!=='string')throw new Error('文件/缺失正文不自动转换')
   if(new TextEncoder().encode(v.body).length>20000)throw new Error('正文过大')
   parts.push('message.body='+literal(v.body)+';removeHeader("content-encoding");')
  }else if(raw.type===headerType && rule.type===(phase==='request'?'requestReplace':'responseReplace')){
   if(!object(v.headers))throw new Error('headers无效')
   for(const [name,value] of Object.entries(v.headers)){
    if(name.toLowerCase()==='__proto__' || !/^[!#$%&'*+.^_`|~a-zA-Z0-9-]+$/.test(name) || (typeof value!=='string' && (!Array.isArray(value) || !value.every(item=>typeof item==='string'))))throw new Error('header格式不支持')
    const all=Array.isArray(value)?value:[value]
    if(all.some(item=>/[\r\n\0]/.test(item)))throw new Error('header值不合法')
    parts.push('removeHeader('+literal(name)+');message.headers['+literal(name)+']='+literal(value)+';')
   }
  }else if(raw.type==='addHeader' && rule.type===(phase==='request'?'requestUpdate':'responseUpdate')){
   if(typeof v.key!=='string' || v.key.toLowerCase()==='__proto__' || !/^[!#$%&'*+.^_`|~a-zA-Z0-9-]+$/.test(v.key) || typeof v.value!=='string' || /[\r\n\0]/.test(v.value))throw new Error('header格式不支持')
   parts.push('removeHeader('+literal(v.key)+');message.headers['+literal(v.key)+']='+literal(v.value)+';')
  }else if(raw.type==='replaceResponseStatus' && rule.type==='responseReplace'){
   if(!Number.isInteger(v.statusCode) || Number(v.statusCode)<200 || Number(v.statusCode)>599)throw new Error('仅支持200～599状态')
   parts.push('message.statusCode='+Number(v.statusCode)+';')
  }else throw new Error('存在不支持的修改项：不猜测正则、请求行或条件删除语义')
 }
 if(!parts.length)throw new Error('没有启用的可转换操作')
 const body='var message='+phase+';function removeHeader(name){Object.keys(message.headers).forEach(function(key){if(key.toLowerCase()===name.toLowerCase())delete message.headers[key]})}'+parts.join('')+'return message;'
 const script=phase==='request'?'function onRequest(context,request){'+body+'}':'function onResponse(context,request,response){'+body+'}'
 if(new TextEncoder().encode(script).length>32768)throw new Error('生成脚本超过32KiB')
 return script
}
export function parseProxyPinRules(data:Record<string,unknown>):ProxyPinPreview{
 if(typeof data.enabled!=='boolean' || !Array.isArray(data.rules) || data.rules.length>30)throw new Error('ProxyPin规则需enabled布尔值及最多30项rules')
 const rules:CaptureRule[]=[],unsupported:string[]=[]
 const previous:{request:string[];response:string[]}={request:[],response:[]}
 data.rules.forEach((value,index)=>{
  try{
   if(!object(value) || typeof value.enabled!=='boolean')throw new Error('规则结构无效')
   if(!value.enabled)return
   const phase=value.type==='requestReplace'||value.type==='requestUpdate'?'request':'response'
   const own=filter(value.url), earlier=previous[phase]
   const matched=earlier.length?'('+own+') & !( '+earlier.map(x=>'('+x+')').join(' | ')+' )':own
   earlier.push(own)
   if(matched.length>512)throw new Error('首条命中排除表达式超过512字节')
   rules.push({id:'proxypin-'+index,kind:'script',phase,enabled:data.enabled as boolean,dialect:'mitmproxy',filter:matched,value:operations(value)})
  }catch(cause){unsupported.push('第'+(index+1)+'条：'+(cause instanceof Error?cause.message:'无法转换'))}
 })
 if(new TextEncoder().encode(JSON.stringify(rules)).length>50000)unsupported.push('生成规则总量超过安全导入预算，请拆分')
 return {kind:'proxy-rules',rules,unsupported,total:data.rules.length,warnings:['仅转换内嵌文本正文、Headers及响应状态的明确子集，生成可审阅的JS规则；需要已就绪的断网JS沙箱。','保留同阶段首条命中策略；只要有启用项不支持，就禁止整批带入，避免静默改变规则行为。','生成规则要求小于32KiB的未编码UTF-8报文；文件、远程脚本、条件正则、请求行与redirect不自动导入。导入只替换当前规则草稿，变量和弱网不变，需再次保存。',...(!data.enabled?['源配置总开关关闭，导入规则保持禁用。']:[])]}
}
export function parseProxyPinEnvironment(data:Record<string,unknown>):{variables:Record<string,string>;warnings:string[]}{
 if(typeof data.enabled!=='boolean' || !Array.isArray(data.environments) || data.environments.length>100)throw new Error('ProxyPin环境结构无效')
 const environments=data.environments
 if(!environments.every(object))throw new Error('环境项目格式无效')
 const active=environments.find(item=>item.id===data.activeId && !item.isGlobal)
 if(data.activeId && !active)throw new Error('activeId未匹配到环境，不猜测选中项')
 const selected=[...environments.filter(item=>item.isGlobal===true),...(active?[active]:[])]
 const variables:Record<string,string>=Object.create(null)
 if(data.enabled)for(const env of selected){
  if(!Array.isArray(env.variables) || env.variables.length>1000)throw new Error('环境变量格式无效')
  for(const item of env.variables){
   if(!object(item) || typeof item.enabled!=='boolean')throw new Error('变量项目格式无效')
   if(!item.enabled)continue
   if(typeof item.key!=='string' || typeof item.value!=='string' || item.value.includes('{{'))throw new Error('动态变量或非字符串变量需人工处理')
   variables[item.key]=item.value
  }
 }
 return {variables,warnings:['ProxyPin全局环境加当前activeId环境合并，同名以当前环境覆盖；禁用变量不带入。','未选中的环境保留在原文件，未带入：'+environments.filter(item=>!selected.includes(item)).length+'个。仅合并变量草稿，不执行脚本。',...(!data.enabled?['源环境总开关关闭，本次不带入变量。']:[])]}
}
