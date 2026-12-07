<script setup lang="ts">
import { onBeforeUnmount, shallowRef, watch } from 'vue'
import { ElMessageBox } from 'element-plus'
import { v4 as uuid } from 'uuid'
import { captureApi } from '@/api/networkCapture'
const props=defineProps<{file:File;valid:boolean;ready:boolean}>()
const emit=defineEmits<{imported:[id:string]}>()
const name=shallowRef('HAR导入 '+new Date().toLocaleDateString()),busy=shallowRef(false),error=shallowRef(''),token=shallowRef(uuid())
let controller:AbortController|undefined,generation=0
function reset(){generation++;controller?.abort();busy.value=false;error.value='';token.value=uuid()}
watch(()=>props.file,reset);onBeforeUnmount(reset)
async function submit(){
 if(busy.value || !props.valid || !props.ready || !name.value.trim())return
 const expected=generation,file=props.file,title=name.value.trim();busy.value=true;error.value=''
 try{
  await ElMessageBox.confirm('将上传此HAR并新建本人历史会话，保留原文件和派生HTTP归档；不会发送其中的请求。可能包含敏感信息，确认导入？','导入独立历史会话',{type:'warning',confirmButtonText:'确认导入',cancelButtonText:'取消',autofocus:false})
  if(expected!==generation)return
  controller=new AbortController();const result=await captureApi.importHAR(file,title,token.value,controller.signal)
  if(expected===generation)emit('imported',result.id)
 }catch(cause){if(expected===generation && cause instanceof Error)error.value=cause.message+'；若请求结果不明，请先刷新会话核对。本窗口重试使用相同导入编号。'}
 finally{if(expected===generation)busy.value=false}
}
</script>
<template>
 <section class="har-import" aria-label="保存HAR历史会话">
  <p class="har-note">仅确认后上传，最多8MiB / 5000条。原始HAR完整保留；生成的.mitm为派生HTTP数据，不保证线缆字节、TLS/WS等协议细节；不支持或超限条目会拒绝整次导入，不静默丢弃。上传期间关闭窗口不保证取消已提交保存，请刷新核对。</p>
  <div class="har-actions"><el-input v-model="name" maxlength="60" :disabled="busy" aria-label="HAR历史会话名称" /><el-button type="primary" :loading="busy" :disabled="!valid || !ready || !name.trim()" @click="submit">{{ready?'导入为独立历史会话':'等待新后端支持导入'}}</el-button></div>
  <el-alert v-if="error" :title="error" type="error" :closable="false" />
 </section>
</template>
<style scoped>
.har-import { margin-top:16px;border-top:1px solid var(--el-border-color-light);padding-top:12px;min-width:0; }
.har-actions { display:flex;gap:10px;flex-wrap:wrap;margin:12px 0; }
.har-actions .el-input { flex:1;min-width:160px; }
.har-note { font-size:12px;line-height:1.8;color:var(--el-text-color-secondary);overflow-wrap:anywhere; }
</style>
