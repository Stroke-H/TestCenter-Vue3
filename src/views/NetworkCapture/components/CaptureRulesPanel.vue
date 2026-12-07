<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import {v4 as uuid} from 'uuid'
import { ElMessageBox } from 'element-plus'
import CaptureRuleEditor from './CaptureRuleEditor.vue'
import CaptureNetworkProfile from './CaptureNetworkProfile.vue'
import CaptureRuleHistory from './CaptureRuleHistory.vue'
import CaptureImportPreview from './CaptureImportPreview.vue'
import { captureRuleNames, emptyRuleDocument, type CaptureRule, type CaptureRuleDocument } from '../debugTypes'
const visible = defineModel<boolean>({ required: true })
const props = defineProps<{ document: CaptureRuleDocument; readonly: boolean; busy: boolean; error: string; sessionID: string; historyReady: boolean; fileMockReady:boolean; delayReady?:boolean;scriptReady?:boolean;networkReady?:boolean }>()
const emit = defineEmits<{ save: [document: CaptureRuleDocument]; reload: [] }>()
const draft = ref<CaptureRuleDocument>(emptyRuleDocument())
const variables = shallowRef('{}')
const validation = shallowRef('')
const variableHint = '{{变量名}}'
const editorOpen = shallowRef(false)
const historyOpen = shallowRef(false)
const importOpen = shallowRef(false)
watch([visible, () => props.sessionID], () => { importOpen.value = false })
function applyRules(rules:CaptureRule[]){if(!props.readonly && !props.busy)draft.value.rules=rules.map(rule=>({...rule,id:uuid()}))}
function applyVariables(value: Record<string,string>) { if (!props.readonly && !props.busy) { variables.value = JSON.stringify(value,null,2); validation.value = '' } }
watch(visible,value=>{ if(!value) {historyOpen.value=false;editorOpen.value=false} })
function applyHistory(value: CaptureRuleDocument) {
 if (props.readonly || props.busy) return
 draft.value = { ...JSON.parse(JSON.stringify(value)), revision:props.document.revision }
 variables.value = JSON.stringify(value.variables,null,2);validation.value=''
}
const editing = shallowRef<CaptureRule>()
const dirty = computed(() => JSON.stringify(draft.value.network) !== JSON.stringify(props.document.network) || JSON.stringify(draft.value.rules) !== JSON.stringify(props.document.rules) || variables.value !== JSON.stringify(props.document.variables, null, 2))
function load() { draft.value = JSON.parse(JSON.stringify(props.document)); variables.value = JSON.stringify(props.document.variables, null, 2); validation.value = '' }
watch(visible, value => { if (value) load() })
watch(() => props.document, () => { if (visible.value) load() })
function edit(rule?: CaptureRule) { editing.value = rule; editorOpen.value = true }
function update(rule: CaptureRule) {
 const index = draft.value.rules.findIndex(item => item.id === rule.id)
 if (index >= 0) draft.value.rules.splice(index, 1, rule)
 else draft.value.rules.push(rule)
}
function move(index: number, direction: number) {
 const next = index + direction
 if (next < 0 || next >= draft.value.rules.length) return
 const items = [...draft.value.rules]; [items[index], items[next]] = [items[next]!, items[index]!]; draft.value.rules = items
}
function save() {
 try {
  const parsed: unknown = JSON.parse(variables.value)
  if (!parsed || Array.isArray(parsed) || typeof parsed !== 'object' || Object.values(parsed).some(value => typeof value !== 'string')) throw new Error()
  emit('save', { ...draft.value, variables: parsed as Record<string, string> }); validation.value = ''
 } catch { validation.value = '变量需为 JSON 对象，且所有值为字符串，例如 {"base_url":"https://example.test"}' }
}
async function reload() {
 if (dirty.value && !props.readonly) {
  try { await ElMessageBox.confirm('重新载入会放弃当前未保存草稿，继续？', '重新载入', { confirmButtonText: '放弃并载入', cancelButtonText: '保留草稿', type: 'warning', autofocus: false }) } catch { return }
 }
 emit('reload')
}
async function beforeClose(done: () => void) {
 if (!dirty.value || props.readonly) { done(); return }
 try { await ElMessageBox.confirm('尚有未保存的配置草稿，确定关闭？', '放弃草稿', { type: 'warning', confirmButtonText: '放弃', cancelButtonText: '继续编辑', autofocus: false }); done() } catch { /* keep editing */ }
}
</script>
<template>
 <el-drawer v-model="visible" title="会话规则与环境变量" size="min(800px, 96vw)" :before-close="beforeClose">
  <div class="rules-heading"><el-tag effect="plain">版本 {{ document.revision }}</el-tag><span>顺序执行 · 原生过滤器</span><el-button size="small" :disabled="busy || !historyReady" @click="historyOpen=true">{{ historyReady ? '配置历史' : '配置历史（等待后端更新）' }}</el-button><el-button v-if="!readonly" size="small" :disabled="busy || draft.rules.length >= 30" @click="edit()">新增规则</el-button></div>
  <el-alert :title="readonly ? '当前会话配置只读。复制为新会话后可修改，不会热改正在进行的请求。' : '配置仅在会话启动时生效，保存采用版本校验，旧页面不会覆盖新配置。'" type="info" :closable="false" />
  <CaptureNetworkProfile v-model="draft.network" :readonly="readonly || busy" :ready="!!networkReady" />
  <div class="rules-list">
   <article v-for="(rule,index) in draft.rules" :key="rule.id" class="rule-item">
    <div class="rule-title"><el-switch v-model="rule.enabled" :disabled="readonly || busy" :aria-label="captureRuleNames[rule.kind] + '启用状态'" /><strong>{{ captureRuleNames[rule.kind] }}</strong><el-tag size="small" type="info">{{ rule.phase === 'request' ? '请求' : '响应' }}</el-tag><span v-if="rule.kind === 'breakpoint'" class="rule-timeout">{{ rule.timeout }}秒后{{ rule.timeout_action === 'abort' ? '中止' : '放行' }}</span></div>
    <code class="rule-filter">{{ rule.filter }}</code>
    <p v-if="rule.kind==='delay'" class="rule-timeout">HTTP 层延迟 {{ rule.timeout }} 秒 · 不改变系统网络</p>
    <div v-if="!readonly" class="rule-actions"><el-button size="small" text :disabled="busy || index === 0" @click="move(index,-1)">上移</el-button><el-button size="small" text :disabled="busy || index === draft.rules.length - 1" @click="move(index,1)">下移</el-button><el-button size="small" text :disabled="busy" @click="edit(rule)">编辑</el-button><el-button size="small" text type="danger" :disabled="busy" @click="draft.rules.splice(index,1)">移除</el-button></div>
   </article>
   <el-empty v-if="!draft.rules.length" :image-size="55" description="无增强规则，按原生代理行为转发" />
  </div>
  <div class="variables-heading"><h3 class="variables-title">会话变量</h3><el-button size="small" :disabled="busy" @click="importOpen=true">导入预览</el-button></div><p class="rules-hint">规则值、构建请求 URL/正文支持 {{ variableHint }}。变量会保存到本人的数据库配置，不建议存放长期密钥。</p>
  <el-input v-model="variables" type="textarea" :autosize="{minRows:3,maxRows:8}" :readonly="readonly || busy" aria-label="环境变量 JSON" />
  <el-alert v-if="validation || error" :title="validation || error" type="error" :closable="false" class="rules-error" />
  <template #footer><el-button :disabled="busy" @click="reload">重新载入</el-button><el-button v-if="!readonly" type="primary" :loading="busy" @click="save">保存配置版本</el-button></template>
  <CaptureRuleEditor v-model="editorOpen" :rule="editing" :session-i-d="sessionID" :file-mock-ready="fileMockReady" :delay-ready="delayReady" :script-ready="scriptReady" @save="update" />
  <CaptureRuleHistory v-model="historyOpen" :session-i-d="sessionID" :current="document" :readonly="readonly" :busy="busy" @apply="applyHistory" />
  <CaptureImportPreview v-if="importOpen" v-model="importOpen" :session-i-d="sessionID" :editable="!readonly" :busy="busy" :current-variables="variables" :script-ready="scriptReady" @rules="applyRules" @apply="applyVariables" />
 </el-drawer>
</template>
<style scoped>
.rules-heading { display: flex; align-items: center; flex-wrap: wrap; gap: 12px; margin-bottom: 15px; color: var(--el-text-color-secondary); font-size: 12px; }
.rules-heading .el-button { margin-left: auto; }
.rules-list { display: grid; gap: 12px; margin: 18px 0; }
.rule-item { min-width: 0; padding: 12px 14px; border: 1px solid var(--el-border-color-light); border-radius: 10px; }
.rule-title { display: flex; align-items: center; flex-wrap: wrap; gap: 9px; font-size: 13px; }
.rule-filter { display: block; margin: 8px 0; overflow-wrap: anywhere; color: var(--el-text-color-secondary); font-size: 12px; }
.rule-actions { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 4px; }
.rule-timeout, .rules-hint { font-size: 12px; line-height: 1.8; color: var(--el-text-color-secondary); }
.variables-title { font-size: 14px; margin: 20px 0 6px; }
.variables-heading { display:flex;align-items:baseline;gap:12px;flex-wrap:wrap; }
.rules-error { margin-top: 12px; }
</style>
