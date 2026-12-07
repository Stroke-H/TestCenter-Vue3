import { onBeforeUnmount, shallowRef } from 'vue'
import { captureApi, type CaptureStorageUsage, type CaptureArchiveCheck } from '@/api/networkCapture'

export function useCaptureStorage() {
 const usage=shallowRef<CaptureStorageUsage>()
 const checks=shallowRef<CaptureArchiveCheck[]>([])
 const busy=shallowRef(false), error=shallowRef('')
 let pending:AbortController|undefined
 let disposed=false
 function reset(){pending?.abort();pending=undefined;usage.value=undefined;checks.value=[];busy.value=false;error.value=''}
 async function run<T>(action:(signal:AbortSignal)=>Promise<T>,apply:(value:T)=>void){
  if(busy.value || disposed)return
  const controller=new AbortController();pending=controller;busy.value=true;error.value=''
  try{const value=await action(controller.signal);if(!controller.signal.aborted){apply(value);return value}}
  catch(cause){if(!controller.signal.aborted)error.value=cause instanceof Error?cause.message:'检查未完成，请重试'}
  finally{if(pending===controller){busy.value=false;pending=undefined}}
 }
 onBeforeUnmount(()=>{disposed=true;reset()})
 return {usage,checks,busy,error,reset,
  load:(id:string)=>run(signal=>captureApi.storage(id,signal),value=>{usage.value=value}),
  verify:(id:string,name:string)=>run(signal=>captureApi.verifyArchive(id,name,signal),value=>{checks.value=[...checks.value.filter(item=>item.name!==name),value]}),
  reclaim:(id:string)=>run(signal=>captureApi.reclaim(id,signal),()=>{})}
}
