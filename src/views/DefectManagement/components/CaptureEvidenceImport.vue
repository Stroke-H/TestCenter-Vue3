<script setup lang="ts">
import {onBeforeUnmount,shallowRef,watch} from 'vue'
import {ElMessageBox} from 'element-plus'
import {captureBridgeLimit,captureEvidenceText} from '@/features/captureBridge'
const props=defineProps<{disabled:boolean;context:string}>()
const emit=defineEmits<{append:[text:string]}>()
const visible=shallowRef(false),text=shallowRef(''),error=shallowRef(''),busy=shallowRef(false)
let generation=0
function reset(){generation++;text.value='';error.value='';busy.value=false}
watch(()=>props.context,()=>{visible.value=false;reset()},{flush:'sync'})
watch(visible,value=>{if(!value)reset()})
onBeforeUnmount(reset)
async function choose(event:Event){
 reset();const input=event.target as HTMLInputElement,file=input.files?.[0];input.value=''
 if(!file)return
 if(file.size>captureBridgeLimit){error.value='文件最多128KiB';return}
 const expected=generation;busy.value=true
 try{const value=captureEvidenceText(await file.text());if(expected===generation)text.value=value}
 catch(cause){if(expected===generation)error.value=cause instanceof Error?cause.message:'证据无法解析'}
 finally{if(expected===generation)busy.value=false}
}
async function apply(){
 if(props.disabled||busy.value||!text.value)return
 const expected=generation,value=text.value;busy.value=true
 try{
  await ElMessageBox.confirm('仅追加到当前缺陷的补充说明，不上传附件、不自动提交。之后正常提交缺陷时，内容可能按原同步勾选发到飞书空间；请确认脱敏内容可共享。','追加脱敏证据',{type:'warning',confirmButtonText:'追加到草稿',cancelButtonText:'取消',autofocus:false})
  if(expected===generation&&!props.disabled){emit('append',value);visible.value=false}
 }catch{/* cancelled */}
 finally{if(expected===generation)busy.value=false}
}
</script>
<template>
 <el-button size="small" :disabled="disabled" @click="visible=true">带入抓包证据</el-button>
 <el-dialog v-if="visible" v-model="visible" title="带入抓包脱敏证据" width="min(720px,95vw)" append-to-body :close-on-click-modal="false">
  <section class="evidence-import">
   <p class="evidence-note">选择抓包详情“平台联动”导出的capture-evidence.json。仅接收允许字段，不带入原URL、请求头值、正文或错误原文；文件不是可信签名，来源需人工核对。</p>
   <input type="file" accept=".json,application/json" aria-label="选择脱敏抓包证据" :disabled="busy" @change="choose" />
   <pre v-if="text" class="evidence-preview">{{text}}</pre>
   <el-alert v-if="error" :title="error" type="error" :closable="false" />
  </section><template #footer><el-button @click="visible=false">取消</el-button><el-button type="primary" :disabled="disabled||!text" :loading="busy" @click="apply">确认追加</el-button></template>
 </el-dialog>
</template>
<style scoped>
.evidence-import{min-width:0;max-height:65vh;overflow:auto}.evidence-import input{max-width:100%}
.evidence-note{font-size:12px;line-height:1.8;color:var(--el-text-color-secondary)}
.evidence-preview{max-height:300px;overflow:auto;white-space:pre-wrap;overflow-wrap:anywhere;padding:12px;border-radius:8px;background:var(--el-fill-color-light);font-size:12px}
</style>
