<script setup lang="ts">
import {onBeforeUnmount,shallowRef,watch} from 'vue'
import {ElMessageBox} from 'element-plus'
import {captureBridgeLimit,parseCaptureCase,type CaptureCaseFile} from '@/features/captureBridge'
const props=defineProps<{project:string;environment:string;suites:{id:number;name:string}[];disabled:boolean}>()
const emit=defineEmits<{apply:[value:{file:CaptureCaseFile;suiteID:number|null;suiteName:string;project:string;environment:string}]}>()
const visible=shallowRef(false),loading=shallowRef(false),error=shallowRef(''),file=shallowRef<CaptureCaseFile>(),suiteID=shallowRef<number|null>(null),suiteName=shallowRef('抓包导入'),confirmed=shallowRef(false),caseName=shallowRef('')
let generation=0
function reset(){generation++;loading.value=false;error.value='';file.value=undefined;confirmed.value=false;caseName.value=''}
watch([visible,()=>props.project,()=>props.environment],reset,{flush:'sync'})
onBeforeUnmount(reset)
async function choose(event:Event){
 reset();const input=event.target as HTMLInputElement,selected=input.files?.[0];input.value=''
 if(!selected)return
 if(selected.size>captureBridgeLimit){error.value='文件最多128KiB';return}
 const expected=generation;loading.value=true
 try{const value=parseCaptureCase(await selected.text());if(expected===generation){file.value=value;caseName.value=value.request.name}}
 catch(cause){if(expected===generation)error.value=cause instanceof Error?cause.message:'文件无法解析'}
 finally{if(expected===generation)loading.value=false}
}
async function apply(){
 if(!file.value||props.disabled||!props.project||!confirmed.value||loading.value||!caseName.value.trim()||caseName.value.length>60||(!suiteID.value&&!suiteName.value.trim()))return
 const expected=generation,project=props.project,environment=props.environment,value=JSON.parse(JSON.stringify(file.value)) as CaptureCaseFile
 value.request.name=caseName.value.trim()
 const group=suiteID.value,name=suiteName.value.trim();loading.value=true
 try{
  await ElMessageBox.confirm('仅新增一个未执行Case，保存到当前浏览器的短剧接口配置。目标项目'+project+' / '+environment+'；路径将使用目标项目环境，不沿用抓包域名。未配置变量会拒绝运行。继续？','确认导入Case',{type:'warning',confirmButtonText:'新增未执行Case',cancelButtonText:'取消',autofocus:false})
  if(expected!==generation||props.disabled)return
  emit('apply',{file:value,suiteID:group,suiteName:name,project,environment});visible.value=false
 }catch{/* cancelled */}
 finally{if(expected===generation)loading.value=false}
}
</script>
<template>
 <el-button size="small" :disabled="disabled" @click="visible=true">导入抓包Case</el-button>
 <el-dialog v-if="visible" v-model="visible" title="导入抓包Case · 不自动运行" width="min(800px,95vw)" append-to-body :close-on-click-modal="false">
  <section class="case-import" v-loading="loading">
   <el-alert title="仅接受抓包页生成的变量化Case文件。当前项目和环境由接口页选择；若不正确，请先取消并切换。不会导入删除账号卡片，不覆盖原Case。" type="info" :closable="false" />
   <p class="case-note">目标：{{project||'尚未选择项目'}} / {{environment}}。来源域名仅供核对，不用于执行。配置依然保存在本浏览器，不是服务端共享Case库。</p>
   <label class="case-picker">选择抓包Case文件<input type="file" accept=".json,application/json" aria-label="选择抓包Case文件" :disabled="loading" @change="choose" /></label>
   <template v-if="file">
    <el-form label-position="top" @submit.prevent>
     <el-form-item label="目标接口组"><el-select v-model="suiteID" :disabled="loading" aria-label="目标接口组"><el-option label="新建接口组" :value="null" /><el-option v-for="suite in suites" :key="suite.id" :value="suite.id" :label="suite.name" /></el-select></el-form-item>
     <el-form-item v-if="suiteID===null" label="新接口组名称"><el-input v-model="suiteName" maxlength="60" :disabled="loading" /></el-form-item>
     <el-form-item label="Case名称"><el-input v-model="caseName" maxlength="60" :disabled="loading" aria-label="抓包Case名称" /></el-form-item>
    </el-form>
    <pre class="case-preview">{{JSON.stringify({...file.request,source_origin:file.source.origin,variables:file.variables},null,2)}}</pre>
    <el-checkbox v-model="confirmed" :disabled="loading">已核对目标项目、环境、接口组和请求路径；变量需自行配置前置提取</el-checkbox>
   </template>
   <el-alert v-if="error" :title="error" type="error" :closable="false" />
  </section>
  <template #footer><el-button @click="visible=false">取消</el-button><el-button type="primary" :loading="loading" :disabled="disabled||!project||!file||!confirmed||!caseName.trim()" @click="apply">预览确认后新增</el-button></template>
 </el-dialog>
</template>
<style scoped>
.case-import{max-height:65vh;overflow:auto;overscroll-behavior:contain;min-width:0}
.case-note{font-size:12px;line-height:1.8;color:var(--el-text-color-secondary);overflow-wrap:anywhere}
.case-picker{display:grid;gap:10px;padding:12px;margin:14px 0;border:1px dashed var(--el-border-color);border-radius:8px;font-size:12px}
.case-picker input{max-width:100%}
.case-preview{max-height:240px;overflow:auto;white-space:pre-wrap;overflow-wrap:anywhere;background:var(--el-fill-color-light);border-radius:8px;padding:12px;font-size:12px}
</style>
