<script setup lang="ts">
import { computed, shallowRef, watch } from 'vue'
import { ElMessage } from 'element-plus'
import type { CaptureDetail, CapturePreview } from '@/api/networkCapture'
import {
 buildCurlCommand,
 copyToClipboard,
 diagnoseFlowError,
 formatAdaptiveBody,
 methodClass,
 parseFlowUrl,
 statusTagType,
} from '../utils/flowHelpers'
import CaptureMessageList from './CaptureMessageList.vue'
import CaptureNativeInspection from './CaptureNativeInspection.vue'
import CaptureBodyDecoder from './CaptureBodyDecoder.vue'
import CapturePlatformHandoff from './CapturePlatformHandoff.vue'

const props = defineProps<{
 detail?: CaptureDetail
 loading: boolean
 preview?: CapturePreview
 bodyLoading: boolean
 canReplay: boolean
 busy: boolean
 hasBaseline: boolean
 sessionID?: string
 inspectionReady?: boolean
 docked?: boolean
}>()
const emit = defineEmits<{
 close: []
 loadBody: [side: 'request' | 'response']
 loadMessage: [index: number]
 resetBody: []
 replay: []
 baseline: []
 compare: []
 toggleDock: []
}>()

const side = shallowRef<'request' | 'response' | 'messages' | 'meta'>('response')
const decoderOpen = shallowRef(false)
const headerFilter = shallowRef('')
const prettyJson = shallowRef(true)
const headersCollapsed = shallowRef(false)
const queryCollapsed = shallowRef(false)
let lastAutoLoadedKey = ''

watch([() => props.sessionID, () => props.detail?.id, side, () => props.loading], () => {
 decoderOpen.value = false
}, { flush: 'sync' })

watch(() => props.detail?.id, () => {
 headerFilter.value = ''
 lastAutoLoadedKey = ''
 if (!props.detail) return
 if (['tcp', 'udp'].includes(props.detail.kind) || props.detail.has_websocket) {
  side.value = 'messages'
 } else if (props.detail.response_status || props.detail.error) {
  side.value = 'response'
 } else {
  side.value = 'request'
 }
}, { immediate: true, flush: 'sync' })

const activeHttpSide = computed<'request' | 'response'>(() => (side.value === 'request' ? 'request' : 'response'))
const parsedUrl = computed(() => parseFlowUrl(props.detail?.url || ''))
const rawHeaders = computed(() => props.detail?.[activeHttpSide.value === 'request' ? 'request_headers' : 'response_headers'] || [])
const filteredHeaders = computed(() => {
 const q = headerFilter.value.trim().toLowerCase()
 if (!q) return rawHeaders.value
 return rawHeaders.value.filter(h => h.name.toLowerCase().includes(q) || h.value.toLowerCase().includes(q))
})
const body = computed(() => props.detail?.[activeHttpSide.value === 'request' ? 'request_body' : 'response_body'])
const bodySize = computed(() => {
 const size = body.value?.raw_bytes ?? 0
 if (size < 0) return '未知'
 if (size < 1024) return `${size} B`
 return `${(size / 1024).toFixed(1)} KiB`
})
const adaptiveBody = computed(() =>
 formatAdaptiveBody(props.preview?.text, rawHeaders.value, prettyJson.value)
)
const safeImageSrc = computed(() => {
 if (!props.preview?.base64) return ''
 const contentType = rawHeaders.value.find(h => h.name.toLowerCase() === 'content-type')?.value?.toLowerCase() || ''
 const match = contentType.match(/^image\/(png|jpeg|jpg|gif|webp)/)
 return match ? `data:image/${match[1]};base64,${props.preview.base64}` : ''
})
const errorDiagnosis = computed(() => diagnoseFlowError(props.detail?.error))
const metaText = computed(() =>
 JSON.stringify(
  {
   id: props.detail?.id,
   client: props.detail?.client,
   error: props.detail?.error,
   extensions: props.detail?.extensions,
   rule_revision: props.detail?.rule_revision,
   rule_trace: props.detail?.rule_trace,
   breakpoint: props.detail?.breakpoint,
  },
  null,
  2
 )
)

function changeSide() {
 lastAutoLoadedKey = ''
 emit('resetBody')
}

watch(
 [() => props.detail?.id, side, () => body.value?.artifact_id, () => body.value?.raw_bytes],
 ([flowID, currentSide, artifactID, rawBytes]) => {
  if (!flowID || !artifactID || props.preview || props.bodyLoading) return
  if (currentSide !== 'request' && currentSide !== 'response') return
  const bytes = rawBytes ?? 0
  if (bytes <= 0 || bytes > 262144) return
  const key = `${flowID}:${currentSide}:${artifactID}`
  if (lastAutoLoadedKey === key) return
  lastAutoLoadedKey = key
  emit('loadBody', currentSide)
 },
 { immediate: true, flush: 'post' }
)

async function handleCopy(text: string, label: string) {
 const ok = await copyToClipboard(text)
 if (ok) ElMessage.success(`已复制${label}`)
 else ElMessage.warning('当前浏览器环境未授予剪贴板权限')
}

async function copyCurl() {
 if (!props.detail) return
 const bodyData = side.value === 'request' ? props.preview : undefined
 await handleCopy(buildCurlCommand(props.detail, bodyData), 'cURL 命令')
}
</script>

<template>
 <component
  :is="docked ? 'aside' : 'el-drawer'"
  v-bind="docked ? { class: 'inspector-docked', 'aria-label': '协议详情面板' } : { modelValue: !!detail || loading, title: '流量详情', size: 'min(820px, 95vw)', onClose: () => emit('close') }"
 >
  <div v-loading="loading" class="inspector-shell">
   <template v-if="detail">
    <header class="inspector-sticky-bar">
     <div class="sticky-top-row">
      <div class="head-badges">
       <span class="method-pill" :class="methodClass(detail.method)">{{ detail.method || detail.kind.toUpperCase() }}</span>
       <el-tag size="small" :type="statusTagType(detail)">{{ detail.error ? 'ERR' : detail.response_status || '—' }}</el-tag>
       <el-tag size="small" effect="plain">{{ detail.kind.toUpperCase() }}</el-tag>
       <span v-if="detail.client" class="head-client mono-dim">{{ detail.client }}</span>
      </div>
      <div class="head-controls">
       <el-button size="small" text @click="emit('toggleDock')">{{ docked ? '弹窗' : '停靠' }}</el-button>
       <el-button size="small" text @click="emit('close')">关闭</el-button>
      </div>
     </div>

     <div class="sticky-nav-row">
      <el-radio-group v-model="side" size="small" class="inspector-tabs" @change="changeSide">
       <el-radio-button value="request">请求 ({{ detail.request_headers?.length || 0 }})</el-radio-button>
       <el-radio-button value="response">响应 ({{ detail.response_headers?.length || 0 }})</el-radio-button>
       <el-radio-button v-if="detail.has_websocket || ['tcp', 'udp'].includes(detail.kind)" value="messages">
        消息 ({{ detail.message_count || 0 }})
       </el-radio-button>
       <el-radio-button value="meta">诊断</el-radio-button>
      </el-radio-group>

      <div class="inspector-actions">
       <el-button size="small" @click="copyCurl">cURL</el-button>
       <el-button
        size="small"
        :disabled="!canReplay || busy || detail.kind !== 'http' || detail.has_websocket || detail.breakpoint?.state === 'paused'"
        @click="emit('replay')"
       >
        重放
       </el-button>
       <el-button size="small" @click="emit('baseline')">基准</el-button>
       <el-button size="small" :disabled="!hasBaseline" @click="emit('compare')">对比</el-button>
       <CaptureNativeInspection :session-i-d="sessionID || ''" :flow-i-d="detail.id" :active="canReplay" :ready="!!inspectionReady" />
       <CapturePlatformHandoff :session-i-d="sessionID || ''" :flow="detail" />
      </div>
     </div>
    </header>

    <div class="inspector-body">
     <div class="url-bar">
      <code class="detail-url">{{ detail.url || detail.id }}</code>
      <el-button size="small" text @click="handleCopy(detail.url || detail.id, 'URL')">复制</el-button>
     </div>

     <el-alert v-if="detail.error" type="error" :closable="false" class="diagnosis-alert" :title="detail.error">
      <template #default>
       <p class="diagnosis-tip">{{ errorDiagnosis }}</p>
      </template>
     </el-alert>

     <CaptureMessageList
      v-if="side === 'messages'"
      :messages="detail.messages || []"
      :preview="preview"
      :loading="bodyLoading"
      @load="emit('loadMessage', $event)"
     />

     <section v-else-if="side === 'meta'" class="inspector-section meta-section">
      <div class="section-bar">
       <strong>协议元数据 / 规则命中轨迹</strong>
       <el-button size="small" text @click="handleCopy(metaText, '元数据')">复制</el-button>
      </div>
      <pre class="detail-code is-tall">{{ metaText }}</pre>
     </section>

     <template v-else>
      <section v-if="side === 'request' && parsedUrl.queryParams.length" class="inspector-section">
       <div class="section-bar">
        <button type="button" class="collapse-trigger" @click="queryCollapsed = !queryCollapsed">
         <strong>Query 参数 ({{ parsedUrl.queryParams.length }})</strong>
         <span class="collapse-hint">{{ queryCollapsed ? '展开' : '收起' }}</span>
        </button>
       </div>
       <el-table v-if="!queryCollapsed" :data="parsedUrl.queryParams" size="small" border max-height="260">
        <el-table-column prop="name" label="参数" min-width="110" show-overflow-tooltip />
        <el-table-column prop="value" label="值" min-width="150" show-overflow-tooltip />
       </el-table>
      </section>

      <section class="inspector-section">
       <div class="section-bar">
        <button type="button" class="collapse-trigger" @click="headersCollapsed = !headersCollapsed">
         <strong>Headers ({{ filteredHeaders.length }}/{{ rawHeaders.length }})</strong>
         <span class="collapse-hint">{{ headersCollapsed ? '展开' : '收起' }}</span>
        </button>
        <el-input v-if="!headersCollapsed" v-model="headerFilter" size="small" clearable placeholder="过滤 Header" class="header-filter" />
       </div>
       <el-table v-if="!headersCollapsed" :data="filteredHeaders" size="small" border max-height="300" empty-text="当前协议没有 HTTP Headers">
        <el-table-column prop="name" label="名称" min-width="120" show-overflow-tooltip />
        <el-table-column prop="value" label="值" min-width="160" show-overflow-tooltip />
       </el-table>
      </section>

      <section class="inspector-section body-section">
       <div class="section-bar">
        <div class="body-title-group">
         <strong>正文 · {{ body?.state || '无正文' }} ({{ bodySize }})</strong>
         <el-tag v-if="preview?.decoded_encoding" size="small" type="success" effect="light">
          已解压 {{ preview.decoded_encoding.toUpperCase() }} · {{ ((preview.decoded_bytes ?? 0) / 1024).toFixed(1) }} KiB
         </el-tag>
         <el-tag v-else-if="preview?.text" size="small" effect="plain">{{ adaptiveBody.label }}</el-tag>
        </div>
        <div class="body-actions">
         <el-checkbox v-if="preview?.text" v-model="prettyJson" size="small" label="自动格式化" />
         <el-button v-if="preview?.text" size="small" text @click="handleCopy(adaptiveBody.formatted, '正文')">复制正文</el-button>
         <el-button size="small" type="primary" plain :loading="bodyLoading" :disabled="!body?.artifact_id" @click="emit('loadBody', activeHttpSide)">
          按需读取
         </el-button>
         <el-button size="small" :disabled="!body?.artifact_id || !sessionID" @click="decoderOpen = true">本地解码</el-button>
        </div>
       </div>
       <p class="detail-note">已支持 br / gzip / deflate 自动安全解压预览（上限 256 KiB）；≤ 256 KiB 正文自动读取，不渲染 HTML、不自动执行。</p>
       <el-alert v-if="preview?.decode_warning" type="warning" :closable="false" :title="preview.decode_warning" />
       <el-alert v-else-if="preview?.base64 && !preview.text && !safeImageSrc" type="info" :closable="false" title="当前正文为二进制或无法直接转为文本，可点击“本地解码”查看，或停止后下载归档。" />
       <img v-if="safeImageSrc" :src="safeImageSrc" alt="响应图片预览" class="image-preview" />
       <el-table v-else-if="preview && prettyJson && adaptiveBody.mode === 'form' && adaptiveBody.formParams.length" :data="adaptiveBody.formParams" size="small" border max-height="320">
        <el-table-column prop="name" label="字段" min-width="130" show-overflow-tooltip />
        <el-table-column prop="value" label="值" min-width="180" show-overflow-tooltip />
       </el-table>
       <pre v-else-if="preview" class="detail-code is-tall">{{ adaptiveBody.formatted || preview.base64 || '正文未保存或为空' }}</pre>
       <el-alert v-if="preview?.truncated" title="预览内容已截断（原数据超过预览上限）；完整数据请在停止会话后下载原生归档。" type="info" :closable="false" />
       <CaptureBodyDecoder
        v-if="decoderOpen && detail && sessionID"
        v-model="decoderOpen"
        :session-i-d="sessionID"
        :flow-i-d="detail.id"
        :side="activeHttpSide"
       />
      </section>
     </template>
    </div>
   </template>
   <div v-else class="inspector-empty">正在读取协议详情…</div>
  </div>
 </component>
</template>

<style scoped>
.inspector-docked {
 display: flex;
 flex-direction: column;
 min-width: 0;
 min-height: 0;
 width: 100%;
 height: 100%;
 border: 1px solid var(--el-border-color-light);
 border-radius: 12px;
 background: var(--el-bg-color);
 overflow: hidden;
}
.inspector-shell {
 display: flex;
 flex-direction: column;
 width: 100%;
 height: 100%;
 min-width: 0;
 min-height: 0;
 box-sizing: border-box;
 overflow: hidden;
}
.inspector-sticky-bar {
 display: flex;
 flex-direction: column;
 gap: 6px;
 padding: 8px 12px;
 border-bottom: 1px solid var(--el-border-color-lighter);
 background: var(--el-fill-color-blank);
 flex-shrink: 0;
}
.sticky-top-row,
.sticky-nav-row {
 display: flex;
 align-items: center;
 justify-content: space-between;
 gap: 8px;
 flex-wrap: wrap;
}
.head-badges,
.head-controls {
 display: flex;
 align-items: center;
 gap: 6px;
 flex-wrap: wrap;
 min-width: 0;
}
.method-pill {
 font-family: var(--el-font-family-mono, monospace);
 font-size: 12px;
 font-weight: 700;
}
.method-pill.is-get {
 color: var(--el-color-success-dark-2);
}
.method-pill.is-post {
 color: var(--el-color-warning-dark-2);
}
.method-pill.is-put {
 color: var(--el-color-primary);
}
.method-pill.is-delete {
 color: var(--el-color-danger);
}
.mono-dim {
 font-size: 11px;
 color: var(--el-text-color-secondary);
 font-family: var(--el-font-family-mono, monospace);
}
.inspector-tabs {
 flex-shrink: 0;
}
.inspector-actions {
 display: flex;
 flex-wrap: wrap;
 gap: 5px;
}
.inspector-actions :deep(.el-button) {
 margin-left: 0;
}
.inspector-body {
 flex: 1 1 auto;
 min-width: 0;
 min-height: 0;
 overflow-y: auto;
 padding: 10px 12px 14px;
 display: flex;
 flex-direction: column;
 gap: 12px;
}
.url-bar {
 display: flex;
 align-items: center;
 justify-content: space-between;
 gap: 8px;
 padding: 6px 10px;
 border-radius: 8px;
 background: var(--el-fill-color-light);
 flex-shrink: 0;
}
.detail-url {
 font-size: 12px;
 font-family: var(--el-font-family-mono, monospace);
 color: var(--el-text-color-primary);
 overflow-wrap: anywhere;
 line-height: 1.5;
 max-height: 60px;
 overflow: auto;
}
.diagnosis-alert {
 flex-shrink: 0;
}
.diagnosis-tip {
 margin: 4px 0 0;
 font-size: 12px;
 line-height: 1.6;
}
.inspector-section,
.meta-section {
 display: flex;
 flex-direction: column;
 gap: 8px;
 min-width: 0;
 width: 100%;
}
.body-section,
.meta-section {
 flex: 1 0 auto;
}
.section-bar {
 display: flex;
 flex-wrap: wrap;
 align-items: center;
 justify-content: space-between;
 gap: 8px;
 font-size: 12px;
}
.collapse-trigger {
 display: inline-flex;
 align-items: center;
 gap: 8px;
 padding: 0;
 border: 0;
 background: transparent;
 color: var(--el-text-color-primary);
 font: inherit;
 cursor: pointer;
}
.collapse-hint {
 font-size: 11px;
 color: var(--el-color-primary);
}
.body-title-group {
 display: flex;
 flex-wrap: wrap;
 align-items: center;
 gap: 6px;
}
.header-filter {
 width: min(160px, 100%);
}
.body-actions {
 display: flex;
 flex-wrap: wrap;
 align-items: center;
 gap: 6px;
}
.body-actions :deep(.el-button) {
 margin-left: 0;
}
.detail-note {
 margin: 0;
 font-size: 11px;
 color: var(--el-text-color-secondary);
}
.image-preview {
 max-width: 100%;
 max-height: 360px;
 object-fit: contain;
 border-radius: 8px;
 border: 1px solid var(--el-border-color-light);
 background: var(--el-fill-color-lighter);
}
.detail-code {
 margin: 0;
 padding: 12px;
 border-radius: 8px;
 background: var(--el-fill-color-light);
 font-size: 12px;
 font-family: var(--el-font-family-mono, ui-monospace, monospace);
 line-height: 1.6;
 white-space: pre-wrap;
 overflow-wrap: anywhere;
}
.detail-code.is-tall {
 min-height: 220px;
 flex: 1 0 auto;
}
.inspector-empty {
 padding: 24px;
 text-align: center;
 font-size: 12px;
 color: var(--el-text-color-secondary);
}
</style>
