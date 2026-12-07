import { onBeforeUnmount, shallowRef, watch } from 'vue'
import { captureApi } from '@/api/networkCapture'
import type { CaptureRuleAsset } from '../debugTypes'
export function useCaptureMockAsset(sessionID:()=>string,changed:(asset:CaptureRuleAsset)=>void) {
 const loading=shallowRef(false),error=shallowRef('')
 let request:AbortController|undefined
 function cancel(){request?.abort();loading.value=false;error.value=''}
 async function upload(file:File) {
  cancel()
  if(file.size>1024*1024){error.value='文件最多1 MiB';return}
  const id=sessionID();if(!id)return
  const controller=new AbortController();request=controller;loading.value=true
  try {
   const asset=await captureApi.uploadAsset(id,file,controller.signal)
   if(!controller.signal.aborted && sessionID()===id)changed(asset)
  } catch(cause){if(!controller.signal.aborted)error.value=cause instanceof Error?cause.message:'文件上传失败'}
  finally{if(request===controller)loading.value=false}
 }
 watch(sessionID,cancel);onBeforeUnmount(cancel)
 return {loading,error,upload}
}
