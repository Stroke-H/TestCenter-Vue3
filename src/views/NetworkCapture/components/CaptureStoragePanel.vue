<script setup lang="ts">
import { computed, shallowRef, watch } from 'vue'
import { ElMessageBox } from 'element-plus'
import type { CaptureSession } from '@/api/networkCapture'
import { useCaptureStorage } from '../composables/useCaptureStorage'
const props=defineProps<{session?:CaptureSession;ready:boolean}>()
const emit=defineEmits<{reclaimed:[id:string];changed:[]}>()
const open=shallowRef(false)
const confirming=shallowRef(false)
let generation=0
const {usage,checks,busy,error,reset,load,verify,reclaim}=useCaptureStorage()
const terminal=computed(()=>!!props.session && ['stopped','failed','interrupted'].includes(props.session.state))
const canReclaim=computed(()=>terminal.value || props.session?.state==='deleting')
watch(()=>props.session?.id,()=>{generation++;open.value=false;reset()})
watch(open,value=>{if(!value){generation++;reset()}})
function bytes(value:number){return value<1024?`${value} B`:`${(value/1024/1024).toFixed(2)} MiB`}
function show(){if(!props.session)return;reset();open.value=true;void load(props.session.id)}
function manifest(){
 if(!props.session || !checks.value.length)return
 const blob=new Blob([JSON.stringify({version:'capture-integrity-manifest.v1',session_id:props.session.id,checked_at:new Date().toISOString(),archives:checks.value},null,2)],{type:'application/json'})
 const url=URL.createObjectURL(blob),anchor=document.createElement('a');anchor.href=url;anchor.download=`capture-integrity-${props.session.id}.json`;anchor.click();setTimeout(()=>URL.revokeObjectURL(url),1000)
}
async function confirmReclaim(){
 const session=props.session,epoch=generation;if(!session || !canReclaim.value || busy.value || confirming.value)return
 confirming.value=true
 try{
  await ElMessageBox.confirm(`永久回收「${session.name}」的抓包流量、事件、规则历史、本机会话目录和对应隔离容器/卷。保留共享 CA 与审计记录；无法撤销。建议先下载原生归档。`,'确认回收单个会话',{type:'warning',confirmButtonText:'永久回收此会话',cancelButtonText:'取消',autofocus:false,closeOnClickModal:false})
  if(epoch!==generation || !open.value || props.session?.id!==session.id || !canReclaim.value)return
  const result=await reclaim(session.id)
  if(result?.reclaimed){open.value=false;emit('reclaimed',session.id)}else if(open.value)emit('changed')
 }catch{/* user cancelled */}finally{confirming.value=false}
}
</script>
<template>
 <el-button size="small" :disabled="!session || !ready" @click="show">存储与归档</el-button>
 <el-dialog v-model="open" title="存储与归档" width="min(760px, 94vw)" append-to-body destroy-on-close :close-on-click-modal="false">
  <section v-if="session" class="storage-panel" aria-live="polite">
   <div class="storage-heading"><strong>{{ session.name }}</strong><el-button size="small" :loading="busy" @click="load(session.id)">刷新占用</el-button></div>
   <el-alert v-if="error" :title="error" type="error" :closable="false" />
   <div v-if="usage" class="storage-grid">
    <div class="metric"><span>本机缓存 · {{ usage.host_files }} 个文件</span><strong>{{ bytes(usage.host_bytes) }}</strong></div>
    <div class="metric"><span>专用隔离卷</span><strong>{{ usage.volume_bytes!==null ? bytes(usage.volume_bytes) : usage.volume_state==='absent' ? '无独立卷' : '暂不可读取' }}</strong></div>
    <div class="metric"><span>数据库记录（非字节占用）</span><strong>{{ usage.flows }} 条流量</strong><small>{{ usage.events }} 条事件 · {{ usage.rule_versions }} 个规则版本</small></div>
   </div>
   <p class="storage-note">缓存与隔离卷可能含重复副本，分别统计，不合并为逻辑数据量。隔离卷不可达不代表占用为零；本机 4 GiB 软配额不含隔离卷。</p>
   <section class="archive-section">
    <h3 class="section-title">归档检查</h3>
    <p class="storage-note">仅检查已结束会话。按持久化归档解析并计算 SHA-256，不依赖页面折叠内容；必要时会回收归档到本机缓存。解析通过不代表网络采集没有遗漏。</p>
    <div class="storage-actions"><el-button :disabled="!terminal || busy" size="small" @click="verify(session.id,'native.mitm')">检查原始归档</el-button><el-button v-if="session.edited_archive_ready" :disabled="!terminal || busy" size="small" @click="verify(session.id,'native-edited.mitm')">检查编辑快照</el-button><el-button :disabled="!checks.length || busy" size="small" @click="manifest">下载校验清单</el-button></div>
    <article v-for="item in checks" :key="item.name" class="archive-result">
     <strong>{{ item.name }} · 解析通过</strong><span>{{ bytes(item.bytes) }} · {{ item.records }} 条原生记录 · {{ item.missing_bodies }} 处正文未记录/响应缺失</span>
     <span>协议：{{ Object.entries(item.protocols).map(([kind,count])=>`${kind}: ${count}`).join(' / ') || '空归档' }}</span>
     <span>采集结束标记：{{ item.health==='complete' ? '已完整结束' : item.health==='incomplete' ? '异常或未完整结束' : '不可确认（导入归档等情况可能无标记）' }}</span>
     <code class="archive-hash">SHA-256 {{ item.sha256 }}</code>
    </article>
    <p class="storage-note">原生记录数可能因编辑、删除、非 HTTP 协议或历史快照与列表不同；不能仅凭数量不同判损坏。校验清单不含 URL、请求头或正文，不是签名安全证明。</p>
   </section>
   <div class="storage-danger"><div><strong>回收此会话</strong><p class="storage-note">仅限已停止 / 失败 / 中断会话。中途失败可重试，不自动清理其他历史。</p></div><el-button type="danger" plain :disabled="!canReclaim || busy" @click="confirmReclaim">{{ session.state==='deleting' ? '重试回收' : '回收会话' }}</el-button></div>
  </section>
  <template #footer><el-button @click="open=false">关闭</el-button></template>
 </el-dialog>
</template>
<style scoped>
.storage-panel{display:grid;gap:16px;max-height:65vh;overflow:auto;padding:2px;min-width:0}.storage-heading,.storage-actions,.storage-danger{display:flex;align-items:center;justify-content:space-between;flex-wrap:wrap;gap:12px}.storage-heading{overflow-wrap:anywhere}.storage-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(180px,1fr));gap:10px}.metric{display:grid;align-content:start;gap:8px;padding:14px;background:var(--el-fill-color-light);border-radius:10px;min-width:0}.metric span,.metric small{font-size:12px;color:var(--el-text-color-secondary)}.metric strong{font-size:18px}.storage-note{font-size:12px;line-height:1.8;color:var(--el-text-color-secondary);margin:0}.section-title{margin:0;font-size:14px}.archive-section{display:grid;gap:12px}.storage-actions{justify-content:flex-start}.archive-result{display:grid;gap:8px;padding:14px;border:1px solid var(--el-border-color-light);border-radius:10px;font-size:12px;overflow-wrap:anywhere}.archive-hash{word-break:break-all;color:var(--el-text-color-secondary)}.storage-danger{border-top:1px solid var(--el-border-color-light);padding-top:16px;font-size:13px}.storage-actions :deep(.el-button)+.el-button{margin-left:0}
</style>
