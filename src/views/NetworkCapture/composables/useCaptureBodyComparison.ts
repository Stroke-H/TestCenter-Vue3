import { onBeforeUnmount, shallowRef, watch } from 'vue'
import { captureApi } from '@/api/networkCapture'
import { compareBodyText, type BodyComparison } from '../utils/bodyDiff'
export function useCaptureBodyComparison(context:()=>{sessionID:string;before:string;after:string;side:'request'|'response'}) {
 const comparison=shallowRef<BodyComparison>(),loading=shallowRef(false),error=shallowRef('')
 let request:AbortController|undefined
 const key=()=>JSON.stringify(context())
 function reset(){request?.abort();comparison.value=undefined;loading.value=false;error.value=''}
 async function load() {
  reset();const value=context(),expected=key()
  if(!value.sessionID || !value.before || !value.after)return
  const controller=new AbortController();request=controller;loading.value=true
  try{
   const results=await Promise.all([captureApi.body(value.sessionID,value.before,value.side,controller.signal),captureApi.body(value.sessionID,value.after,value.side,controller.signal)])
   if(controller.signal.aborted || key()!==expected)return
   if(results.some(item=>item.state!=='complete' || item.truncated || !!item.base64)){error.value='正文为流式缺失、截断、压缩或二进制数据，不能据预览确认完整差异；请下载原生归档。';return}
   comparison.value=compareBodyText(results[0]!.text,results[1]!.text)
  }catch(cause){if(!controller.signal.aborted)error.value=cause instanceof Error?cause.message:'正文读取失败'}
  finally{if(request===controller)loading.value=false}
 }
 watch(key,reset);onBeforeUnmount(reset)
 return {comparison,loading,error,load}
}
