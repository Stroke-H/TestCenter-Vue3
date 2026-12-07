<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, shallowRef, watch } from 'vue'
import { ElMessageBox } from 'element-plus'
import { captureIsActive, type CaptureSession } from '@/api/networkCapture'
import { useCaptureDebugger } from '../composables/useCaptureDebugger'
import type { CaptureBreakpoint, CaptureRequestDraft, CaptureRuleDocument } from '../debugTypes'
import CaptureRulesPanel from './CaptureRulesPanel.vue'
import CaptureRequestComposer from './CaptureRequestComposer.vue'
import CaptureBreakpointEditor from './CaptureBreakpointEditor.vue'
import CaptureNativeInspection from './CaptureNativeInspection.vue'
import CaptureNativeGateway from './CaptureNativeGateway.vue'
import CaptureImportPreview from './CaptureImportPreview.vue'
const props = defineProps<{ session?: CaptureSession; historyReady: boolean; fileMockReady:boolean; inspectionReady?: boolean; delayReady?:boolean; nativeReady?:boolean;harImportReady?:boolean;scriptReady?:boolean;networkReady?:boolean }>()
const emit = defineEmits<{ changed: [flowID?: string]; inspect: [flowID: string]; imported:[id:string] }>()
const { document, breakpoints, busy, error, notice, loadRules, execute, save } = useCaptureDebugger(() => props.session, id => emit('changed', id))
const rulesOpen = shallowRef(false)
const composerOpen = shallowRef(false)
const editorOpen = shallowRef(false)
const importOpen = shallowRef(false)
watch(() => props.session?.id, () => { importOpen.value = false })
const editing = shallowRef<CaptureBreakpoint>()
const now = shallowRef(Date.now())
const active = computed(() => captureIsActive(props.session))
watch(() => props.session?.id, () => { rulesOpen.value = false; composerOpen.value = false; editorOpen.value = false; editing.value = undefined })
let clock: ReturnType<typeof setInterval> | undefined
onMounted(() => { clock = setInterval(() => { now.value = Date.now() }, 1000) })
onBeforeUnmount(() => clearInterval(clock))
const remaining = (item: CaptureBreakpoint) => Math.max(0, Math.ceil(item.deadline - now.value / 1000))
function edit(item: CaptureBreakpoint) { editing.value = item; editorOpen.value = true }
async function resume(token: string, edit?: Record<string, unknown>) {
 if (await execute('breakpoint.resume', { token, edit })) editorOpen.value = false
}
async function abort(token: string) {
 const id=props.session?.id
 try { await ElMessageBox.confirm('确认中止这条请求？客户端可能收到连接中断。', '中止断点', { type: 'warning', confirmButtonText: '确认中止', cancelButtonText: '取消', autofocus: false }); if(id===props.session?.id) await execute('breakpoint.abort', { token }) } catch { /* cancellation */ }
}
async function send(request: CaptureRequestDraft) { if (await execute('request.send', request)) composerOpen.value = false }
async function saveDocument(value: CaptureRuleDocument) { await save(value) }
</script>
<template>
 <section class="debug-panel">
  <header class="debug-toolbar"><div><strong>规则与调试</strong><span>配置版本 {{ document.revision }} · 启动时固定</span></div><div class="debug-actions"><el-button size="small" :disabled="!session || busy" @click="rulesOpen = true">会话规则</el-button><el-button size="small" :disabled="!session || busy" @click="loadRules">重载配置</el-button><el-button size="small" :disabled="!active || busy" @click="composerOpen = true">构建请求</el-button></div></header>
  <el-alert v-if="error || notice" :title="error || notice" :type="error ? 'error' : 'info'" :closable="false" />
  <div class="debug-actions inspection-entry"><CaptureNativeInspection :session-i-d="session?.id || ''" :active="active" :ready="!!inspectionReady" /><CaptureNativeGateway :session-i-d="session?.id || ''" :active="session?.state==='running'" :interactive="session?.kind==='interactive'" :ready="!!nativeReady" /><el-button size="small" @click="importOpen=true">文件导入预览</el-button></div>
  <div v-if="breakpoints.length" class="breakpoint-list" aria-label="等待处理的断点">
   <article v-for="item in breakpoints" :key="item.token" class="breakpoint-item">
    <div class="breakpoint-title"><el-tag size="small" type="warning">{{ item.phase === 'request' ? '请求断点' : '响应断点' }}</el-tag><strong>{{ item.method }}</strong><span>{{ remaining(item) }} 秒</span></div>
    <button class="breakpoint-url" type="button" @click="emit('inspect',item.id)">{{ item.url }}</button>
    <div class="breakpoint-actions"><el-button size="small" :disabled="busy" @click="resume(item.token)">原样放行</el-button><el-button size="small" :disabled="busy" @click="edit(item)">编辑并放行</el-button><el-button size="small" type="danger" plain :disabled="busy" @click="abort(item.token)">中止</el-button></div>
   </article>
  </div>
  <p v-else class="debug-empty">{{ active ? '暂无等待处理的断点；规则中的超时策略由引擎独立执行。' : '未启动时可编辑规则；启动后可构建请求、处理断点与重放 HTTP。' }}</p>
  <CaptureRulesPanel v-model="rulesOpen" :session-i-d="session?.id || ''" :file-mock-ready="fileMockReady" :delay-ready="delayReady" :script-ready="scriptReady && session?.kind==='interactive'" :network-ready="networkReady && session?.kind==='interactive'" :history-ready="historyReady" :document="document" :readonly="session?.state !== 'draft'" :busy="busy" :error="error" @save="saveDocument" @reload="loadRules" />
  <CaptureRequestComposer v-model="composerOpen" :busy="busy" :error="error" :session-i-d="session?.id || ''" @send="send" />
  <CaptureBreakpointEditor v-model="editorOpen" :item="editing" :busy="busy" :error="error" @resume="resume" />
  <CaptureImportPreview v-if="importOpen" v-model="importOpen" :session-i-d="session?.id || ''" :har-import-ready="harImportReady" @imported="emit('imported',$event)" />
 </section>
</template>
<style scoped>
.debug-panel { min-width: 0; padding: 15px 16px; border: 1px solid var(--el-border-color-light); border-radius: 14px; background: var(--el-bg-color); }
.debug-toolbar { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: 12px; }
.debug-toolbar strong { font-size: 13px; }
.debug-toolbar span { margin-left: 10px; color: var(--el-text-color-secondary); font-size: 11px; }
.debug-actions { display: flex; flex-wrap: wrap; gap: 8px; }
.debug-actions .el-button { margin-left: 0; }
.inspection-entry { margin-top: 12px; }
.debug-empty { font-size: 12px; color: var(--el-text-color-secondary); margin: 12px 0 0; line-height: 1.8; }
.breakpoint-list { display: grid; gap: 10px; margin-top: 14px; }
.breakpoint-item { padding: 12px; border: 1px solid var(--el-color-warning-light-7); background: var(--el-color-warning-light-9); border-radius: 9px; }
.breakpoint-title { display: flex; gap: 10px; align-items: center; font-size: 12px; }
.breakpoint-title span { margin-left: auto; color: var(--el-color-warning-dark-2); }
.breakpoint-url { display: block; max-width: 100%; overflow-wrap: anywhere; border: 0; background: transparent; text-align: left; padding: 10px 0; font: inherit; font-size: 12px; cursor: pointer; color: var(--el-text-color-regular); }
.breakpoint-actions { display: flex; flex-wrap: wrap; gap: 8px; }
.breakpoint-actions .el-button { margin-left: 0; }
</style>
