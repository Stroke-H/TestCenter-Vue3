<script setup lang="ts">
import { onBeforeUnmount,shallowRef,watch } from 'vue'
import {captureApi,type CaptureDetail} from '@/api/networkCapture'
import {makeCaptureCase,makeCaptureEvidence,type CaptureCaseFile} from '@/features/captureBridge'
const props=defineProps<{sessionID:string;flow:CaptureDetail}>()
const visible=shallowRef(false),busy=shallowRef(false),error=shallowRef(''),draft=shallowRef<CaptureCaseFile>(),evidence=shallowRef(''),reviewed=shallowRef(false)
let controller:AbortController|undefined,generation=0
function reset(){generation++;controller?.abort();busy.value=false;error.value='';draft.value=undefined;evidence.value='';reviewed.value=false}
watch([()=>props.sessionID,()=>props.flow.id],()=>{visible.value=false;reset()},{flush:'sync'})
watch(visible,value=>{if(!value)reset()})
onBeforeUnmount(reset)
async function prepare(){
 const savedEvidence=evidence.value;reset();evidence.value=savedEvidence;const expected=generation,session=props.sessionID,flow=props.flow
 busy.value=true;controller=new AbortController()
 try{
  const preview=(flow.request_body?.raw_bytes??-1)===0?undefined:await captureApi.body(session,flow.id,'request',controller.signal)
  const result=makeCaptureCase(session,flow,preview)
  if(expected===generation)draft.value=result
 }catch(cause){if(expected===generation)error.value=cause instanceof Error?cause.message:'无法生成Case'}
 finally{if(expected===generation)busy.value=false}
}
function open(){reset();visible.value=true;try{evidence.value=JSON.stringify(makeCaptureEvidence(props.sessionID,props.flow),null,2)}catch{error.value='当前流量编号不支持导出'}}
function download(text:string,name:string){
 const url=URL.createObjectURL(new Blob([text],{type:'application/json'}))
 const link=document.createElement('a');link.href=url;link.download=name;link.click()
 setTimeout(()=>URL.revokeObjectURL(url),1000)
}
</script>
<template>
 <el-button size="small" :disabled="!sessionID" @click="open">平台联动</el-button>
 <el-dialog v-if="visible" v-model="visible" title="平台联动 · 先脱敏再带入" width="min(860px,95vw)" append-to-body :close-on-click-modal="false">
  <section class="capture-handoff" v-loading="busy">
   <el-alert title="不自动发送请求、不创建缺陷、不上传飞书。下载到本机后，需到目标页面再次预览确认。URL路径/字段名仍可能敏感，下载前请人工核对。" type="warning" :closable="false" />
   <h3 class="handoff-heading">接口Case</h3>
   <p class="handoff-note">只支持普通HTTP的JSON请求。所有查询值、非JSON Content-Type的请求头值及正文叶子值转为待填写变量；不把登录凭据带入文件。Case导入后需配置前置提取或手动填写变量才能运行。</p>
   <el-button size="small" :loading="busy" :disabled="flow.kind!=='http' || flow.has_websocket" @click="prepare">读取请求并生成Case预览</el-button>
   <pre v-if="draft" class="handoff-preview">{{JSON.stringify(draft,null,2)}}</pre>
   <el-checkbox v-if="draft" v-model="reviewed">已核对URL路径、字段名和来源信息可以导出；它们没有自动脱敏</el-checkbox>
   <el-button v-if="draft" size="small" type="primary" :disabled="!reviewed" @click="download(JSON.stringify(draft,null,2),'capture-case.json')">下载Case文件</el-button>
   <h3 class="handoff-heading">缺陷证据</h3>
   <p class="handoff-note">仅协议、状态、保存状态、数量与定位编号。不含URL、Headers值、正文、错误原文。缺陷页“带入抓包证据”确认后只追加补充说明，不自动提交；正常提交时仍受原飞书同步勾选控制。</p>
   <pre v-if="evidence" class="handoff-preview">{{evidence}}</pre>
   <el-button size="small" :disabled="!evidence" @click="download(evidence,'capture-evidence.json')">下载脱敏证据</el-button>
   <el-alert v-if="error" :title="error" type="error" :closable="false" />
  </section><template #footer><el-button @click="visible=false">关闭并清空</el-button></template>
 </el-dialog>
</template>
<style scoped>
.capture-handoff{max-height:65vh;overflow:auto;overscroll-behavior:contain;min-width:0}
.handoff-heading{font-size:14px;margin:20px 0 10px}
.handoff-note{font-size:12px;line-height:1.8;color:var(--el-text-color-secondary)}
.handoff-preview{white-space:pre-wrap;overflow-wrap:anywhere;max-height:260px;overflow:auto;background:var(--el-fill-color-light);padding:12px;border-radius:8px;font-size:12px}
</style>
