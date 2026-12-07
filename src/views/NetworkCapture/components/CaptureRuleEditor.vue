<script setup lang="ts">
import { computed, reactive, shallowRef, watch } from 'vue'
import { v4 as uuid } from 'uuid'
import { captureRuleNames, type CaptureRule, type CaptureRuleKind } from '../debugTypes'
import CaptureMockFileInput from './CaptureMockFileInput.vue'
import CaptureScriptEditor from './CaptureScriptEditor.vue'
const visible = defineModel<boolean>({ required: true })
const props = defineProps<{ rule?: CaptureRule; sessionID:string; fileMockReady:boolean; delayReady?:boolean;scriptReady?:boolean }>()
const emit = defineEmits<{ save: [rule: CaptureRule] }>()
const draft = reactive<CaptureRule>({ id: '', kind: 'header', enabled: true, phase: 'request', dialect: 'mitmproxy', filter: '~http', name: 'X-Test', value: '', status: 403, timeout: 60, timeout_action: 'resume' })
const error = shallowRef('')
const uploading=shallowRef(false)
const kinds = computed(()=> (Object.keys(captureRuleNames) as CaptureRuleKind[]).filter(kind=>(kind!=='mock_file' || props.fileMockReady) && (kind!=='delay' || props.delayReady) && (kind!=='script' || props.scriptReady)))
const requestOnly = computed(() => ['block', 'mock', 'mock_file','map_remote', 'host'].includes(draft.kind))
watch(visible, value => {
 if (value) {
  Object.assign(draft, { id: uuid(), kind: 'header', enabled: true, phase: 'request', dialect: 'mitmproxy', filter: '~http', name: 'X-Test', value: '', status: 403, timeout: 60, timeout_action: 'resume',asset:undefined }, props.rule)
  uploading.value=false
  error.value = ''
 }
})
function changeKind() {
 draft.dialect = draft.kind === 'host' ? 'host-exact' : 'mitmproxy'
 draft.filter = draft.kind === 'host' ? '' : '~http'
 if (requestOnly.value) draft.phase = 'request'
 draft.asset=undefined
 if (['mock','mock_file'].includes(draft.kind)) draft.status = 200
 if(draft.kind==='mock_file')draft.value=''
 if(draft.kind==='delay'){draft.timeout=1;draft.value=''}
 if(draft.kind==='breakpoint')draft.timeout=60
}
function save() {
 if (!draft.filter.trim()) { error.value = '请填写匹配条件'; return }
 if(uploading.value)return
 if(draft.kind==='delay' && (!Number.isInteger(draft.timeout) || !draft.timeout || draft.timeout<1 || draft.timeout>10)){error.value='HTTP延迟需为1～10的整数秒';return}
 if(draft.kind==='mock_file' && !draft.asset){error.value='请先上传文件';return}
 emit('save', { ...draft, filter: draft.filter.trim() }); visible.value = false
}
</script>
<template>
 <el-dialog v-model="visible" :title="rule ? '编辑规则' : '新增规则'" width="min(620px, 94vw)" append-to-body>
  <el-form label-position="top" class="rule-form" @submit.prevent>
   <div class="rule-grid"><el-form-item label="规则类型"><el-select v-model="draft.kind" @change="changeKind"><el-option v-for="kind in kinds" :key="kind" :value="kind" :label="captureRuleNames[kind]" /></el-select></el-form-item><el-form-item label="生效阶段"><el-select v-model="draft.phase" :disabled="requestOnly"><el-option label="请求" value="request" /><el-option label="响应" value="response" /></el-select></el-form-item></div>
   <el-form-item :label="draft.kind === 'host' ? '精确域名（仅本会话，不改系统 Hosts）' : '原生 mitmproxy 过滤表达式'" :error="error"><el-input v-model="draft.filter" maxlength="512" :placeholder="draft.kind === 'host' ? 'api.example.test' : '~http 或 ~u /login'" /></el-form-item>
   <el-form-item v-if="draft.kind === 'header'" label="Header 名称"><el-input v-model="draft.name" placeholder="X-Test" /></el-form-item>
   <CaptureScriptEditor v-if="visible && draft.kind==='script'" v-model="draft.value" :phase="draft.phase" :session-i-d="sessionID" />
   <el-form-item v-if="!['breakpoint','mock_file','delay','script'].includes(draft.kind)" :label="draft.kind === 'host' ? '目标 IP' : draft.kind === 'map_remote' ? '完整目标 HTTP(S) URL' : '规则值 / 文本（支持 {{变量名}}）'"><el-input v-model="draft.value" :type="['body','mock','block'].includes(draft.kind) ? 'textarea' : 'text'" :autosize="{ minRows: 3, maxRows: 8 }" /></el-form-item>
   <el-form-item v-if="draft.kind==='delay'" label="HTTP 延迟秒数（每条1～10秒）"><el-input-number v-model="draft.timeout" :min="1" :max="10" :precision="0" /></el-form-item>
   <el-alert v-if="draft.kind==='delay'" title="仅延迟匹配的HTTP请求或响应；启用规则累计最多30秒。不模拟带宽或真实链路丢包，不改系统网络。模拟HTTP失败请使用阻断请求规则。" type="info" :closable="false" />
   <CaptureMockFileInput v-if="visible && draft.kind==='mock_file'" :session-i-d="sessionID" :asset="draft.asset" @change="draft.asset=$event" @loading="uploading=$event" />
   <el-form-item v-if="['block','mock','mock_file'].includes(draft.kind)" label="返回状态码"><el-input-number v-model="draft.status" :min="200" :max="599" /></el-form-item>
   <div v-if="draft.kind === 'breakpoint'" class="rule-grid"><el-form-item label="超时秒数"><el-input-number v-model="draft.timeout" :min="5" :max="120" /></el-form-item><el-form-item label="超时策略"><el-select v-model="draft.timeout_action"><el-option label="自动放行" value="resume" /><el-option label="自动中止" value="abort" /></el-select></el-form-item></div>
   <el-alert v-if="draft.kind === 'map_remote'" title="请求将发往新地址，原请求头可能包含认证信息。请确认目标可信。" type="warning" :closable="false" />
   <p class="rule-hint">规则按顺序执行。文件响应只使用本会话上传并校验的资源；保存草稿不会立刻生效，启动时固定配置。重放跳过断点。</p>
  </el-form>
  <template #footer><el-button @click="visible = false">取消</el-button><el-button type="primary" :loading="uploading" @click="save">加入配置草稿</el-button></template>
 </el-dialog>
</template>
<style scoped>
.rule-form { max-height:65vh; overflow:auto; overscroll-behavior:contain; padding-right:4px; }
.rule-grid { display: grid; grid-template-columns: repeat(2, minmax(0,1fr)); gap: 14px; }
.rule-hint { color: var(--el-text-color-secondary); font-size: 12px; line-height: 1.8; }
@media(max-width:520px) { .rule-grid { grid-template-columns: minmax(0,1fr); gap: 0; } }
</style>
