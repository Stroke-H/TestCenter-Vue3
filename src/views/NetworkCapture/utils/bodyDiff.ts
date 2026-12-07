export interface BodyDifference { path:string; before:string; after:string }
export interface BodyComparison { mode:'JSON'|'文本'; rows:BodyDifference[]; limited:boolean; rawDifferent:boolean }
// Bounded traversal, not quadratic LCS. Raw inequality remains visible even when JSON normalizes it.
export function compareBodyText(left:string,right:string):BodyComparison {
 const result:BodyComparison={mode:'文本',rows:[],limited:false,rawDifferent:left!==right}
 if(left===right)return result
 let a:unknown,b:unknown,unsafe=false
 try {
  const parse=(value:string)=>JSON.parse(value,(_key,item)=>{if(typeof item==='number' && (!Number.isFinite(item) || (Number.isInteger(item)&&!Number.isSafeInteger(item))))unsafe=true;return item})
  a=parse(left);b=parse(right)
  if(unsafe)throw new Error('unsafe numeric normalization')
  result.mode='JSON'
 }catch{
  const before=left.split('\n'),after=right.split('\n'),count=Math.max(before.length,after.length)
  for(let i=0;i<Math.min(count,2000);i++){
   if(before[i]!==after[i])result.rows.push({path:'第 '+(i+1)+' 行',before:(before[i]??'（不存在）').slice(0,4096),after:(after[i]??'（不存在）').slice(0,4096)})
   if(result.rows.length>=200){result.limited=true;break}
  }
  if(count>2000)result.limited=true
  return result
 }
 let visited=0
 const show=(value:unknown)=>{
  let text:string
  try{text=value===undefined?'（不存在）':JSON.stringify(value)}catch{text='（结构过深，请查看原始正文）'}
  return text.length>4096?text.slice(0,4096)+'…（值截断）':text
 }
 function visit(before:unknown,after:unknown,path:string,depth:number):void {
  if(++visited>2000 || depth>32 || result.rows.length>=200){result.limited=true;return}
  if(before===after)return
  if(before!==null && after!==null && typeof before==='object' && typeof after==='object' && Array.isArray(before)===Array.isArray(after)){
   const x=before as Record<string,unknown>,y=after as Record<string,unknown>
   const keys=Array.isArray(before)?Array.from({length:Math.max(before.length,(after as unknown[]).length)},(_,i)=>String(i)):[...new Set([...Object.keys(x),...Object.keys(y)])]
   for(const key of keys){
    const own=(value:Record<string,unknown>)=>Object.prototype.hasOwnProperty.call(value,key)?value[key]:undefined
    visit(own(x),own(y),(path+'/'+key.replace(/~/g,'~0').replace(/\//g,'~1')).slice(0,1024),depth+1)
    if(result.limited)break
   }
  }else result.rows.push({path:path || '/',before:show(before),after:show(after)})
 }
 visit(a,b,'',0)
 return result
}
