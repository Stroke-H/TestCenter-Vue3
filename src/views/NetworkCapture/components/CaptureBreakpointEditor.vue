<script setup lang="ts">
import { reactive, shallowRef, watch } from 'vue'
import type { CaptureBreakpoint } from '../debugTypes'
const visible = defineModel<boolean>({ required: true })
const props = defineProps<{ item?: CaptureBreakpoint; busy: boolean; error: string }>()
const emit = defineEmits<{ resume: [token: string, edit: Record<string, unknown>] }>()
const draft = reactive({ method: 'GET', url: '', headers: '', replaceBody: false, body: '', replaceStatus: false, status: 200 })
const validation = shallowRef('')
watch(visible, value => {
 if (value) { Object.assign(draft, { method: props.item?.method || 'GET', url: props.item?.url || '', headers: '', replaceBody: false, body: '', replaceStatus: false, status: 200 }); validation.value = '' }
})
function submit() {
 if (!props.item) return
 const edit: Record<string, unknown> = {}
 if (props.item.phase === 'request') { edit.method = draft.method; edit.url = draft.url }
 if (draft.headers.trim()) {
  try {
   const value: unknown = JSON.parse(draft.headers)
   if (!Array.isArray(value) || value.some(item => !item || typeof item.name !== 'string' || typeof item.value !== 'string')) throw new Error()
   edit.headers = value
  } catch { validation.value = 'Headers 需为有序 name/value 数组；留空保持原值'; return }
 }
 if (draft.replaceBody) edit.body = draft.body
 if (props.item.phase === 'response' && draft.replaceStatus) edit.status = draft.status
 validation.value = ''; emit('resume', props.item.token, edit)
}
</script>
<template>
 <el-dialog v-model="visible" title="编辑并放行断点" width="min(680px,94vw)" :close-on-click-modal="false">
  <el-form label-position="top" @submit.prevent>
   <el-alert title="断点仍按原定时限计时；已过期或被处理的断点不会再次执行。" type="warning" :closable="false" />
   <div v-if="item?.phase === 'request'" class="breakpoint-address"><el-select v-model="draft.method" aria-label="请求方法"><el-option v-for="method in ['GET','POST','PUT','PATCH','DELETE','HEAD','OPTIONS']" :key="method" :value="method" :label="method" /></el-select><el-input v-model="draft.url" aria-label="请求URL" /></div>
   <el-form-item label="替换 Headers（留空保留原字段）"><el-input v-model="draft.headers" type="textarea" :autosize="{minRows:2,maxRows:5}" placeholder='[{"name":"Content-Type","value":"application/json"}]' :disabled="busy" /></el-form-item>
   <el-form-item v-if="item?.phase === 'response'" label="状态码"><el-checkbox v-model="draft.replaceStatus">修改状态码</el-checkbox><el-input-number v-if="draft.replaceStatus" v-model="draft.status" :min="200" :max="599" /></el-form-item>
   <el-form-item label="正文"><el-checkbox v-model="draft.replaceBody">替换为以下文本</el-checkbox><el-input v-if="draft.replaceBody" v-model="draft.body" type="textarea" :autosize="{minRows:3,maxRows:8}" :disabled="busy" /></el-form-item>
  </el-form>
  <el-alert v-if="validation || error" :title="validation || error" type="error" :closable="false" />
  <template #footer><el-button :disabled="busy" @click="visible = false">取消编辑</el-button><el-button type="primary" :loading="busy" @click="submit">确认修改并放行</el-button></template>
 </el-dialog>
</template>
<style scoped>
.breakpoint-address { display: grid; grid-template-columns: 110px minmax(0,1fr); gap: 10px; margin: 18px 0; }
@media(max-width:500px) { .breakpoint-address { grid-template-columns: minmax(0,1fr); } }
</style>
