<script setup lang="ts">
import { onBeforeUnmount, shallowRef, watch } from 'vue'
import { captureApi } from '@/api/networkCapture'
const source = defineModel<string>({ required:true })
const props = defineProps<{ phase:'request'|'response'; sessionID:string }>()
const input = shallowRef(JSON.stringify({request:{url:'https://example.test/demo',method:'GET',headers:{},body:''},response:{statusCode:200,headers:{},body:''},env:{}},null,2))
const result=shallowRef(''), error=shallowRef(''), busy=shallowRef(false)
let controller:AbortController|undefined, generation=0
function reset(){generation++;controller?.abort();controller=undefined;busy.value=false;result.value='';error.value=''}
watch([source,()=>props.phase,()=>props.sessionID,input],reset)
onBeforeUnmount(reset)
function example(){source.value=props.phase==='request'?'function onRequest(context, request) {\n  request.headers["X-Test"] = "demo";\n  return request;\n}':'function onResponse(context, request, response) {\n  response.headers["X-Test"] = "demo";\n  return response;\n}'}
async function run(){
 if(busy.value)return
 reset();const expected=generation
 try{
  const parsed:unknown=JSON.parse(input.value)
  if(!parsed || Array.isArray(parsed) || typeof parsed!=='object')throw new Error('请输入JSON对象')
  controller=new AbortController();busy.value=true
  const value=await captureApi.previewScript(props.sessionID,{...parsed,phase:props.phase,script:source.value},controller.signal)
  if(expected===generation)result.value=JSON.stringify(value,null,2)
 }catch(cause){if(expected===generation)error.value=cause instanceof Error?cause.message:'沙箱预览失败'}
 finally{if(expected===generation)busy.value=false}
}
</script>
<template>
 <section class="script-editor">
  <div class="script-heading"><strong>隔离 JavaScript</strong><el-button size="small" @click="example">填入示例</el-button></div>
  <p class="script-hint">onRequest(context, request) / onResponse(context, request, response)，返回修改后的报文，null 中止。context.env 只读；不支持网络、文件、Node、定时器或持久化 session。脚本不展开模板变量。</p>
  <el-input v-model="source" type="textarea" :autosize="{minRows:7,maxRows:14}" maxlength="32768" aria-label="JS脚本代码" />
  <el-collapse><el-collapse-item title="沙箱预览（只执行合成输入，不发送业务请求）" name="preview">
   <el-input v-model="input" type="textarea" :autosize="{minRows:5,maxRows:10}" aria-label="脚本预览输入JSON" />
   <el-button class="script-run" size="small" :loading="busy" @click="run">运行隔离预览</el-button>
   <el-alert v-if="error" :title="error" type="error" :closable="false" />
   <pre v-if="result" class="script-result" aria-label="脚本预览结果">{{result}}</pre>
  </el-collapse-item></el-collapse>
  <p class="script-hint">正文仅支持32KiB内未编码UTF-8文本；失败会中止该流量，不会悄悄按未修改数据转发。预览结果仍需满足平台报文校验。每次创建独立断网容器，适合定向规则，不建议匹配全部高并发流量。</p>
 </section>
</template>
<style scoped>
.script-editor{display:grid;gap:10px;min-width:0}
.script-heading{display:flex;align-items:center;justify-content:space-between;gap:10px;font-size:13px}
.script-hint{margin:0;color:var(--el-text-color-secondary);font-size:12px;line-height:1.8;overflow-wrap:anywhere}
.script-run{margin:12px 0}
.script-result{white-space:pre-wrap;overflow-wrap:anywhere;max-height:240px;overflow:auto;background:var(--el-fill-color-light);border-radius:8px;padding:12px;font-size:12px}
</style>
