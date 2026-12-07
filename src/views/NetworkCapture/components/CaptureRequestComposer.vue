<script setup lang="ts">
import { onBeforeUnmount, reactive, shallowRef, watch } from 'vue'
import { ElMessageBox } from 'element-plus'
import type { CaptureRequestDraft } from '../debugTypes'
const visible = defineModel<boolean>({ required: true })
const props = defineProps<{ busy: boolean; error: string; sessionID: string }>()
const emit = defineEmits<{ send: [request: CaptureRequestDraft] }>()
const draft = reactive({ method: 'GET', url: '', headers: '[]', body: '' })
const validation = shallowRef('')
const confirming = shallowRef(false)
let generation=0
watch([()=>props.sessionID,visible],()=>{generation++},{flush:'sync'})
onBeforeUnmount(()=>{generation++})
watch(() => props.sessionID, () => { Object.assign(draft, { method: 'GET', url: '', headers: '[]', body: '' }); validation.value = '' })
async function send() {
 if(props.busy || confirming.value) return
 try {
  const headers: unknown = JSON.parse(draft.headers)
  if (!Array.isArray(headers) || headers.some(item => !item || typeof item.name !== 'string' || typeof item.value !== 'string')) throw new Error()
  if (!draft.url.trim()) { validation.value = '请填写 HTTP(S) URL，也可引用会话变量'; return }
  validation.value = ''
  const expected=generation, request:CaptureRequestDraft={method:draft.method,url:draft.url.trim(),headers,body:draft.body}
  confirming.value=true
  try {
   await ElMessageBox.confirm('这会真实发送一次请求，可能产生业务副作用。请确认目标、方法和请求体正确。超时不会自动重发。', '确认发送请求', { confirmButtonText: '发送一次', cancelButtonText: '取消', type: 'warning', autofocus: false })
   if(expected===generation && visible.value && !props.busy) emit('send',request)
  } catch { /* cancellation */ }
  finally { confirming.value=false }
 } catch { validation.value = 'Headers 需为 [{"name":"Accept","value":"application/json"}] 格式的数组' }
}
</script>
<template>
 <el-dialog v-model="visible" title="构建 HTTP 请求" width="min(700px, 94vw)" :close-on-click-modal="false">
  <el-form label-position="top" @submit.prevent>
   <div class="request-address"><el-select v-model="draft.method" aria-label="请求方法"><el-option v-for="method in ['GET','POST','PUT','PATCH','DELETE','HEAD','OPTIONS']" :key="method" :value="method" :label="method" /></el-select><el-input v-model="draft.url" placeholder="https://example.test/api 或会话变量 URL" aria-label="请求 URL" :disabled="busy" /></div>
   <el-form-item label="Headers · 有序数组，支持重复字段"><el-input v-model="draft.headers" type="textarea" :autosize="{minRows:2,maxRows:6}" :disabled="busy" /></el-form-item>
   <el-form-item label="请求体 · 仅本次发送，不保存为规则"><el-input v-model="draft.body" type="textarea" :autosize="{minRows:3,maxRows:9}" :disabled="busy" /></el-form-item>
  </el-form>
  <el-alert v-if="validation || error" :title="validation || error" type="error" :closable="false" />
  <p class="composer-note">请求通过当前会话的原生引擎发送并进入流量列表。URL、正文支持会话变量。流式缺失正文与 WebSocket 不支持 HTTP 重放。</p>
  <template #footer><el-button :disabled="busy || confirming" @click="visible = false">关闭</el-button><el-button type="primary" :loading="busy || confirming" @click="send">确认并发送一次</el-button></template>
 </el-dialog>
</template>
<style scoped>
.request-address { display: grid; grid-template-columns: 110px minmax(0,1fr); gap: 10px; margin-bottom: 18px; }
.composer-note { font-size: 12px; line-height: 1.8; color: var(--el-text-color-secondary); }
@media(max-width:500px) { .request-address { grid-template-columns: minmax(0,1fr); } }
</style>
