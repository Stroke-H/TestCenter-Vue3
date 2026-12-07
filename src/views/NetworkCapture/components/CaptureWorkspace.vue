<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, shallowRef, useTemplateRef, watch } from 'vue'
import { Delete, Iphone, Plus, Refresh, Setting } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { useRoute } from 'vue-router'
import { usePermissionStore } from '@/stores'
import { captureApi, captureIsActive, captureStateLabels, type CaptureDetail, type CaptureSession } from '@/api/networkCapture'
import { useCaptureWorkspace } from '../composables/useCaptureWorkspace'
import { copyToClipboard } from '../utils/flowHelpers'
import CaptureSessionForm from './CaptureSessionForm.vue'
import CaptureFlowTable from './CaptureFlowTable.vue'
import CaptureFlowDetails from './CaptureFlowDetails.vue'
import CaptureDebugPanel from './CaptureDebugPanel.vue'
import CaptureFlowDiff from './CaptureFlowDiff.vue'
import CaptureMobileGuide from './CaptureMobileGuide.vue'
import CaptureStoragePanel from './CaptureStoragePanel.vue'
import CaptureUsageGuide from './CaptureUsageGuide.vue'

const permission = usePermissionStore()
const route = useRoute()
const {
 status,
 sessions,
 selected,
 selectedID,
 selectedHost,
 flows,
 total,
 page,
 query,
 kind,
 paused,
 busy,
 loading,
 error,
 detail,
 preview,
 detailLoading,
 bodyLoading,
 refresh,
 loadFlows,
 search,
 select,
 create,
 openDetail,
 closeDetail,
 loadBody,
 loadMessage,
 resetBody,
 clone,
 replay,
 start,
 restart,
 remove,
 stop,
} = useCaptureWorkspace()

const baseline = shallowRef<CaptureDetail>()
const compareOpen = shallowRef(false)
const showForm = shallowRef(false)
const mobileGuideOpen = shallowRef(false)
const debugDrawerOpen = shallowRef(false)
const preferDockedInspector = shallowRef(true)
const wideViewport = shallowRef(typeof window === 'undefined' ? true : window.innerWidth >= 1100)

function updateViewport() {
 wideViewport.value = window.innerWidth >= 1100
}
onMounted(() => window.addEventListener('resize', updateViewport))
onBeforeUnmount(() => window.removeEventListener('resize', updateViewport))

const dockedInspector = computed(() => wideViewport.value && preferDockedInspector.value)
const inspectorOpen = computed(() => !!(detail.value || detailLoading.value))
const stageRef = useTemplateRef<HTMLElement>('stageRef')
const SPLIT_STORAGE_KEY = 'testcenter.capture.inspectorRatio'
function readInitialRatio(): number {
 try {
  const saved = Number(localStorage.getItem(SPLIT_STORAGE_KEY))
  if (Number.isFinite(saved) && saved >= 0.24 && saved <= 0.75) return saved
 } catch { /* ignore storage errors */ }
 return 0.46
}
const inspectorRatio = shallowRef(readInitialRatio())
const resizing = shallowRef(false)
const splitStyle = computed(() => {
 if (!inspectorOpen.value || !dockedInspector.value) return undefined
 const right = Math.round(inspectorRatio.value * 1000) / 10
 const left = Math.round((100 - right) * 10) / 10
 return {
  gridTemplateColumns: `minmax(300px, ${left}%) 10px minmax(320px, ${right}%)`,
 }
})

function clampRatio(next: number, totalWidth: number): number {
 const minRight = Math.min(0.45, Math.max(0.24, 320 / Math.max(totalWidth, 800)))
 const maxRight = Math.max(minRight, Math.min(0.75, 1 - 300 / Math.max(totalWidth, 800)))
 return Math.min(maxRight, Math.max(minRight, next))
}

let activePointerMove: ((e: PointerEvent) => void) | undefined
let activePointerUp: (() => void) | undefined

function stopResize() {
 resizing.value = false
 if (activePointerMove) window.removeEventListener('pointermove', activePointerMove)
 if (activePointerUp) {
  window.removeEventListener('pointerup', activePointerUp)
  window.removeEventListener('pointercancel', activePointerUp)
 }
 activePointerMove = undefined
 activePointerUp = undefined
 try {
  localStorage.setItem(SPLIT_STORAGE_KEY, String(inspectorRatio.value))
 } catch { /* ignore storage errors */ }
}

function startResize(event: PointerEvent) {
 const stage = stageRef.value
 if (!stage || event.button !== 0) return
 event.preventDefault()
 resizing.value = true
 const rect = stage.getBoundingClientRect()
 activePointerMove = (moveEvent: PointerEvent) => {
  if (rect.width <= 0) return
  const next = (rect.right - moveEvent.clientX) / rect.width
  inspectorRatio.value = clampRatio(next, rect.width)
 }
 activePointerUp = () => stopResize()
 window.addEventListener('pointermove', activePointerMove)
 window.addEventListener('pointerup', activePointerUp)
 window.addEventListener('pointercancel', activePointerUp)
}

function resetSplit() {
 inspectorRatio.value = 0.5
 try {
  localStorage.setItem(SPLIT_STORAGE_KEY, '0.5')
 } catch { /* ignore */ }
}

function onResizerKeydown(event: KeyboardEvent) {
 const width = stageRef.value?.getBoundingClientRect().width || 1200
 if (event.key === 'ArrowLeft') {
  event.preventDefault()
  inspectorRatio.value = clampRatio(inspectorRatio.value + 0.03, width)
 } else if (event.key === 'ArrowRight') {
  event.preventDefault()
  inspectorRatio.value = clampRatio(inspectorRatio.value - 0.03, width)
 } else if (event.key === 'Home') {
  event.preventDefault()
  resetSplit()
 }
}

onBeforeUnmount(() => stopResize())

watch(selectedID, () => {
 baseline.value = undefined
 compareOpen.value = false
})

function setBaseline() {
 if (detail.value) {
  baseline.value = JSON.parse(JSON.stringify(detail.value))
  ElMessage.success('已设为本次会话的对比基准')
 }
}
async function debugChanged(id?: string) {
 await refresh()
 if (id && detail.value?.id === id) await openDetail(detail.value)
}
async function importedHAR(id: string) {
 await refresh()
 select(id)
}
async function reclaimed(id: string) {
 if (selectedID.value === id) {
  closeDetail()
  select('')
 }
 await refresh()
}

let linkedSession = ''
watch(
 [() => route.query.capture_session, sessions],
 ([value, items]) => {
  if (typeof value === 'string' && /^[a-f0-9-]{36}$/.test(value) && linkedSession !== value && items.some(item => item.id === value)) {
   linkedSession = value
   select(value)
  }
 },
 { immediate: true }
)

async function inspectFlow(id: string) {
 await openDetail({ id, kind: 'http', method: '', url: '', has_websocket: false })
}
async function confirmReplay() {
 const sessionID = selectedID.value,
  flowID = detail.value?.id
 try {
  await ElMessageBox.confirm('将按原请求再次真实发送一次，可能产生重复业务操作。确定重放？', '原生 HTTP 重放', {
   type: 'warning',
   confirmButtonText: '重放一次',
   cancelButtonText: '取消',
   autofocus: false,
  })
  if (sessionID !== selectedID.value || flowID !== detail.value?.id) return
  if (await replay()) ElMessage.success('已提交重放，请在流量列表查看结果')
 } catch {
  /* cancellation */
 }
}

const canOperate = computed(() => permission.canAccess('capture.operate'))
const canExport = computed(() => permission.canAccess('capture.export'))
const active = computed(() => captureIsActive(selected.value))
const canStart = computed(() => selected.value?.state === 'draft' && status.value?.runtime_ready && canOperate.value)
const canRestart = computed(
 () => !!selected.value && ['stopped', 'failed', 'interrupted'].includes(selected.value.state) && !!status.value?.runtime_ready && canOperate.value
)
const canDelete = computed(() => !!selected.value && !active.value && canOperate.value)
const archiveReady = computed(() => !!selected.value && !active.value && selected.value.state !== 'draft')
const lanHosts = computed(() => status.value?.lan_hosts || [])
const proxyHost = computed(() => {
 if (selectedHost.value) return selectedHost.value
 if (status.value?.recommended_lan_host) return status.value.recommended_lan_host
 return window.location.hostname || '127.0.0.1'
})
const effectiveProxyAddress = computed(() => {
 if (!selected.value?.proxy_port) return ''
 const host = selected.value.listen_host === '127.0.0.1' ? '127.0.0.1' : proxyHost.value
 return `${host}:${selected.value.proxy_port}`
})

async function confirmStart(isRestart = false) {
 const sessionID = selectedID.value
 try {
  await ElMessageBox.confirm(
   isRestart
    ? '将重新启动该抓包会话（保留原设备 IP、规则配置和历史流量）。仅抓取已获得授权的设备与业务流量，不会自动修改手机代理或证书。'
    : '仅抓取已获得授权的设备与业务流量。启动不会修改系统代理或自动信任证书。',
   isRestart ? '重新启动抓包会话' : '启动抓包会话',
   {
    confirmButtonText: isRestart ? '确认重启' : '确认启动',
    cancelButtonText: '取消',
    type: 'warning',
    autofocus: false,
   }
  )
  if (sessionID !== selectedID.value) return
  if (isRestart) await restart()
  else await start()
 } catch {
  /* explicit cancellation */
 }
}
async function confirmDelete(target?: CaptureSession) {
 const item = target || selected.value
 if (!item || captureIsActive(item) || busy.value) return
 try {
  await ElMessageBox.confirm(
   item.state === 'draft'
    ? `确认删除未启动的草稿会话「${item.name}」？此操作不可撤销。`
    : `确认永久删除会话「${item.name}」？将同时清理该会话已抓流量、本机缓存和专用容器/卷，无法撤销。`,
   '删除抓包会话',
   {
    confirmButtonText: '永久删除',
    cancelButtonText: '取消',
    type: 'warning',
    autofocus: false,
   }
  )
  await remove(item.id)
  ElMessage.success('会话已删除')
 } catch {
  /* explicit cancellation */
 }
}
function changePage(value: number) {
 page.value = value
 void loadFlows()
}
async function copyProxyAddress() {
 if (!effectiveProxyAddress.value) return
 if (await copyToClipboard(effectiveProxyAddress.value)) ElMessage.success(`已复制代理地址 ${effectiveProxyAddress.value}`)
}
function handleExport(kindKey: string) {
 if (!selected.value) return
 const url = captureApi.download(selected.value.id, kindKey as 'archive' | 'certificate' | 'har' | 'edited')
 window.open(url, '_blank', 'noopener,noreferrer')
}
</script>

<template>
 <main class="capture-workspace">
  <header class="compact-topbar">
   <div class="topbar-left">
    <h1 class="compact-title">
     <span class="status-dot" :class="status?.runtime_ready ? 'is-ready' : 'is-wait'" :title="status?.runtime_ready ? '引擎已就绪' : '等待后端'" />
     网络抓包
    </h1>
    <CaptureUsageGuide :session="selected" :proxy-host="proxyHost" />

    <div class="session-picker">
     <el-select
      :model-value="selectedID"
      size="small"
      placeholder="选择抓包会话"
      aria-label="选择当前会话"
      class="session-select"
      @update:model-value="select(String($event))"
     >
      <el-option
       v-for="item in sessions"
       :key="item.id"
       :label="`${item.name} · ${captureStateLabels[item.state] || item.state} (${item.flow_count})`"
       :value="item.id"
      >
       <div class="session-option-row">
        <span class="session-option-title">{{ item.name }}</span>
        <span class="session-option-meta">
         {{ captureStateLabels[item.state] || item.state }} ({{ item.flow_count }})
         <button
          v-if="!captureIsActive(item) && canOperate"
          type="button"
          class="option-delete-btn"
          title="删除此会话"
          @click.stop.prevent="confirmDelete(item)"
         >
          ×
         </button>
        </span>
       </div>
      </el-option>
     </el-select>
     <el-button v-if="canOperate" size="small" type="primary" plain :icon="Plus" :disabled="busy" @click="showForm = true">新建</el-button>
    </div>

    <template v-if="selected">
     <el-tag size="small" :type="active ? 'success' : selected.state === 'failed' ? 'danger' : 'info'" effect="light">
      {{ captureStateLabels[selected.state] || selected.state }}
     </el-tag>
     <el-button v-if="canStart" size="small" type="primary" :loading="busy" @click="confirmStart(false)">开始抓包</el-button>
     <el-button v-if="canRestart" size="small" type="primary" plain :loading="busy" @click="confirmStart(true)">重新启动</el-button>
     <el-button v-if="active && canOperate" size="small" type="danger" plain :loading="busy" @click="stop">停止</el-button>
     <el-button size="small" :disabled="busy" @click="clone">复制会话</el-button>
     <el-button v-if="canDelete" size="small" type="danger" text :icon="Delete" :disabled="busy" @click="confirmDelete()">删除</el-button>
    </template>
   </div>

   <div class="topbar-right">
    <div v-if="selected" class="proxy-pill-group">
     <el-select
      v-if="lanHosts.length > 1 && selected.listen_host !== '127.0.0.1'"
      v-model="selectedHost"
      size="small"
      class="host-select"
      aria-label="选择本机网卡 IP"
     >
      <el-option v-for="item in lanHosts" :key="item.ip" :label="`${item.ip} (${item.interface})`" :value="item.ip" />
     </el-select>
     <button
      v-if="effectiveProxyAddress"
      type="button"
      class="proxy-copy-pill"
      title="点击复制代理地址与端口"
      @click="copyProxyAddress"
     >
      <span>代理 {{ effectiveProxyAddress }}</span>
      <span v-if="selected.listen_host !== '127.0.0.1'" class="device-chip">设备 {{ selected.listen_host }}</span>
     </button>
    </div>

    <el-button
     v-if="selected"
     size="small"
     :type="active && selected.listen_host !== '127.0.0.1' ? 'success' : 'default'"
     plain
     :icon="Iphone"
     @click="mobileGuideOpen = true"
    >
     手机证书/引导
    </el-button>

    <el-button size="small" :icon="Setting" :disabled="!selected" @click="debugDrawerOpen = true">规则与调试</el-button>

    <CaptureStoragePanel v-if="selected" :session="selected" :ready="!!status?.lifecycle_ready" @reclaimed="reclaimed" @changed="refresh()" />

    <el-dropdown v-if="selected && canExport && (archiveReady || selected.state !== 'starting')" trigger="click" @command="handleExport">
     <el-button size="small">导出 / 下载</el-button>
     <template #dropdown>
      <el-dropdown-menu>
       <el-dropdown-item v-if="selected.state !== 'starting'" command="certificate">下载公开 CA 证书</el-dropdown-item>
       <el-dropdown-item v-if="archiveReady" command="archive">导出原生归档 (.mitm)</el-dropdown-item>
       <el-dropdown-item v-if="archiveReady" command="har">导出 HAR 文件</el-dropdown-item>
       <el-dropdown-item v-if="archiveReady && selected.edited_archive_ready" command="edited">下载编辑快照</el-dropdown-item>
      </el-dropdown-menu>
     </template>
    </el-dropdown>

    <el-switch v-model="paused" size="small" inline-prompt active-text="暂停" inactive-text="实时" title="暂停/恢复自动轮询列表" />
    <el-button size="small" :icon="Refresh" :disabled="busy" title="立即刷新" @click="refresh(true)" />
   </div>
  </header>

  <div v-if="error || selected?.warning" class="compact-banners">
   <el-alert v-if="error" :title="error" type="error" :closable="false" />
   <el-alert v-if="selected?.warning" :title="selected.warning" type="warning" :closable="false" />
  </div>

  <section ref="stageRef" class="workbench-stage" :class="{ 'has-split': inspectorOpen && dockedInspector, 'is-resizing': resizing }" :style="splitStyle">
   <CaptureFlowTable
    v-model:query="query"
    v-model:kind="kind"
    :flows="flows"
    :total="total"
    :page="page"
    :loading="loading"
    :selected-flow-i-d="detail?.id"
    @search="search"
    @page-change="changePage"
    @select="openDetail"
   />

   <div
    v-if="inspectorOpen && dockedInspector"
    class="split-resizer"
    role="separator"
    aria-orientation="vertical"
    aria-label="左右拖动调整协议列表与流量详情宽度"
    tabindex="0"
    title="左右拖动调整宽度，双击恢复均分"
    @pointerdown="startResize"
    @dblclick="resetSplit"
    @keydown="onResizerKeydown"
   >
    <span class="resizer-grip" />
   </div>

   <CaptureFlowDetails
    v-if="inspectorOpen && dockedInspector"
    :docked="true"
    :session-i-d="selectedID"
    :inspection-ready="!!status?.native_inspection_ready"
    :detail="detail"
    :loading="detailLoading"
    :preview="preview"
    :body-loading="bodyLoading"
    :can-replay="active"
    :busy="busy"
    :has-baseline="!!baseline && baseline.id !== detail?.id"
    @close="closeDetail"
    @load-body="loadBody"
    @load-message="loadMessage"
    @reset-body="resetBody"
    @replay="confirmReplay"
    @baseline="setBaseline"
    @compare="compareOpen = true"
    @toggle-dock="preferDockedInspector = false"
   />
  </section>

  <CaptureFlowDetails
   v-if="!dockedInspector"
   :docked="false"
   :session-i-d="selectedID"
   :inspection-ready="!!status?.native_inspection_ready"
   :detail="detail"
   :loading="detailLoading"
   :preview="preview"
   :body-loading="bodyLoading"
   :can-replay="active"
   :busy="busy"
   :has-baseline="!!baseline && baseline.id !== detail?.id"
   @close="closeDetail"
   @load-body="loadBody"
   @load-message="loadMessage"
   @reset-body="resetBody"
   @replay="confirmReplay"
   @baseline="setBaseline"
   @compare="compareOpen = true"
   @toggle-dock="preferDockedInspector = true"
  />

  <el-dialog v-if="selected && mobileGuideOpen" v-model="mobileGuideOpen" title="手机连接、代理与公开证书" width="min(760px, 94vw)" append-to-body>
   <div v-if="lanHosts.length > 1 && selected.listen_host !== '127.0.0.1'" class="mobile-nic-bar">
    <span>当前本机局域网出口 IP：</span>
    <el-select v-model="selectedHost" size="small" class="host-select" aria-label="切换本机网卡地址">
     <el-option v-for="item in lanHosts" :key="item.ip" :label="`${item.ip} (${item.interface})`" :value="item.ip" />
    </el-select>
   </div>
   <CaptureMobileGuide
    :key="selected.id"
    :session="selected"
    :host="selectedHost"
    :ready="!!status?.mobile_certificate_ready"
   />
  </el-dialog>

  <el-drawer v-model="debugDrawerOpen" title="规则管理 · 断点 · 原生引擎调试" size="min(780px, 95vw)" append-to-body>
   <CaptureDebugPanel
    :session="selected"
    :har-import-ready="!!status?.har_import_ready"
    :script-ready="!!status?.script_ready"
    :network-ready="!!status?.network_profile_ready"
    :native-ready="!!status?.native_expert_ready"
    :delay-ready="!!status?.http_delay_ready"
    :inspection-ready="!!status?.native_inspection_ready"
    :file-mock-ready="!!status?.file_mock_ready"
    :history-ready="!!status?.rule_history_ready"
    @changed="debugChanged"
    @inspect="inspectFlow"
    @imported="importedHAR"
   />
  </el-drawer>

  <CaptureSessionForm v-model="showForm" :busy="busy" @create="create" />
  <CaptureFlowDiff v-model="compareOpen" :session-i-d="selectedID" :baseline="baseline" :current="detail" />
 </main>
</template>

<style scoped>
.capture-workspace {
 display: flex;
 flex-direction: column;
 gap: 8px;
 height: calc(100vh - 84px);
 min-height: 540px;
 max-width: 1920px;
 min-width: 0;
 padding: 10px 14px;
 margin: 0 auto;
 box-sizing: border-box;
}
.compact-topbar {
 display: flex;
 flex-wrap: wrap;
 align-items: center;
 justify-content: space-between;
 gap: 8px 12px;
 padding: 8px 12px;
 border: 1px solid var(--el-border-color-light);
 border-radius: 10px;
 background: var(--el-bg-color);
 flex-shrink: 0;
}
.topbar-left,
.topbar-right {
 display: flex;
 flex-wrap: wrap;
 align-items: center;
 gap: 8px;
 min-width: 0;
}
.compact-title {
 display: inline-flex;
 align-items: center;
 gap: 7px;
 margin: 0;
 font-size: 15px;
 font-weight: 600;
 white-space: nowrap;
}
.status-dot {
 width: 8px;
 height: 8px;
 border-radius: 50%;
 display: inline-block;
}
.status-dot.is-ready {
 background: var(--el-color-success);
 box-shadow: 0 0 0 3px var(--el-color-success-light-8);
}
.status-dot.is-wait {
 background: var(--el-color-info);
}
.session-picker {
 display: inline-flex;
 align-items: center;
 gap: 6px;
}
.session-select {
 width: 230px;
}
.session-option-row {
 display: flex;
 align-items: center;
 justify-content: space-between;
 gap: 10px;
 width: 100%;
}
.session-option-title {
 min-width: 0;
 overflow: hidden;
 text-overflow: ellipsis;
 white-space: nowrap;
}
.session-option-meta {
 display: inline-flex;
 align-items: center;
 gap: 6px;
 flex-shrink: 0;
 font-size: 11px;
 color: var(--el-text-color-secondary);
}
.option-delete-btn {
 display: inline-grid;
 place-items: center;
 width: 16px;
 height: 16px;
 padding: 0;
 border: 0;
 border-radius: 4px;
 background: transparent;
 color: var(--el-text-color-secondary);
 font-size: 13px;
 line-height: 1;
 cursor: pointer;
}
.option-delete-btn:hover {
 background: var(--el-color-danger-light-9);
 color: var(--el-color-danger);
}
.proxy-pill-group {
 display: inline-flex;
 align-items: center;
 gap: 6px;
 flex-wrap: wrap;
}
.host-select {
 width: 175px;
}
.proxy-copy-pill {
 display: inline-flex;
 align-items: center;
 gap: 6px;
 padding: 4px 10px;
 border: 1px solid var(--el-border-color-light);
 border-radius: 6px;
 background: var(--el-fill-color-lighter);
 color: var(--el-text-color-regular);
 font-size: 12px;
 font-family: var(--el-font-family-mono, monospace);
 cursor: pointer;
}
.proxy-copy-pill:hover {
 border-color: var(--el-color-primary-light-5);
 color: var(--el-color-primary);
}
.device-chip {
 padding: 1px 6px;
 border-radius: 4px;
 background: var(--el-color-primary-light-9);
 color: var(--el-color-primary);
 font-size: 11px;
}
.compact-banners {
 display: grid;
 gap: 6px;
 flex-shrink: 0;
}
.mobile-nic-bar {
 display: flex;
 flex-wrap: wrap;
 align-items: center;
 gap: 8px;
 margin-bottom: 12px;
 font-size: 12px;
 color: var(--el-text-color-secondary);
}
.workbench-stage {
 flex: 1;
 min-height: 0;
 min-width: 0;
 display: grid;
 grid-template-columns: minmax(0, 1fr);
 gap: 10px;
}
.workbench-stage.has-split {
 gap: 0;
}
.workbench-stage.is-resizing {
 user-select: none;
 cursor: col-resize;
}
.split-resizer {
 display: grid;
 place-items: center;
 width: 10px;
 height: 100%;
 cursor: col-resize;
 touch-action: none;
}
.resizer-grip {
 width: 3px;
 height: 42px;
 border-radius: 999px;
 background: var(--el-border-color);
 transition: background-color 0.15s, height 0.15s;
}
.split-resizer:hover .resizer-grip,
.split-resizer:focus-visible .resizer-grip,
.workbench-stage.is-resizing .resizer-grip {
 height: 72px;
 background: var(--el-color-primary);
}
.split-resizer:focus-visible {
 outline: none;
}
@media (prefers-reduced-motion: reduce) {
 .resizer-grip {
  transition: none;
 }
}
@media (max-width: 1099px) {
 .capture-workspace {
  height: auto;
  min-height: calc(100vh - 84px);
 }
 .workbench-stage {
  min-height: 540px;
 }
}
@media (max-width: 600px) {
 .capture-workspace {
  padding: 8px;
 }
 .session-select {
  width: 175px;
 }
 .host-select {
  width: 150px;
 }
}
</style>
