<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Bottom, Connection, Delete, Download, Iphone, Search } from '@element-plus/icons-vue'
import LogMessage from './LogMessage.vue'
import LogSearchText from './LogSearchText.vue'

type Entry = { id: number; raw: string; time: string; level: string; category: string; body: string }
const storageKey = 'ios_app_logs_source'
function savedAddress() { try { return localStorage.getItem(storageKey) || '' } catch { return '' } }
const address = ref(savedAddress())
const connectedAddress = ref('')
const status = ref<'idle' | 'connecting' | 'connected' | 'error'>('idle')
const errorMessage = ref('')
const entries = ref<Entry[]>([])
const keyword = ref('')
const level = ref('')
const category = ref('')
const autoScroll = ref(true)
const logPanel = ref<HTMLElement>()
const replayInfo = ref('')
const searching = computed(() => Boolean(keyword.value.trim()))
let lastScrollTop = 0
let touchY = 0
let controller: AbortController | undefined
let sequence = 0
let scrollPending = false
const filtered = computed(() => {
  const query = keyword.value.trim().toLowerCase()
  return entries.value.filter(item => (!level.value || item.level === level.value) && (!category.value || item.category === category.value) && (!query || item.raw.toLowerCase().includes(query)))
})
const statusText = computed(() => ({ idle: '未连接', connecting: '连接中', connected: '实时接收中', error: '连接已中断' })[status.value])
const streamURL = computed(() => {
  const raw = address.value.trim()
  if (!raw) return ''
  try {
    const url = new URL(raw.includes('://') ? raw : `http://${raw}`)
    if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password) return ''
    if (url.pathname === '/') url.pathname = '/logs'
    url.hash = ''
    return url.href
  } catch { return '' }
})

function parse(raw: string): Entry {
  const match = raw.match(/^(\d{2}:\d{2}:\d{2}(?:\.\d+)?)\s*(?:\S+\s+)?(TRACE|DEBUG|INFO|NOTICE|WARN(?:ING)?|ERROR|FAULT|FATAL)\b\s*(.*)$/i)
  const foundLevel = match?.[2]?.toUpperCase() || 'LOG'
  const itemLevel = foundLevel === 'WARNING' ? 'WARN' : foundLevel
  const body = match?.[3] || raw
  const network = /Smart_Logger|【(?:Request|Response)|\b(?:HTTP|URLSession)\b/i.test(raw)
  return { id: ++sequence, raw, time: match?.[1] || '', level: itemLevel, category: network ? 'network' : 'console', body: detail(body) }
}

function scrollToEnd() {
  if (!autoScroll.value || searching.value || scrollPending) return
  scrollPending = true
  void nextTick(() => {
    // Recheck after rendering: the user may have started searching or scrolling.
    if (autoScroll.value && !searching.value && logPanel.value) {
      logPanel.value.scrollTop = logPanel.value.scrollHeight
      lastScrollTop = logPanel.value.scrollTop
    }
    scrollPending = false
  })
}
function jumpToLatest() {
  autoScroll.value = true
  scrollToEnd()
}
function onScroll() {
  const panel = logPanel.value
  if (!panel) return
  const top = panel.scrollTop
  if (!searching.value) {
    if (top < lastScrollTop - 2) autoScroll.value = false
    else if (panel.scrollHeight - top - panel.clientHeight <= 8) autoScroll.value = true
  }
  lastScrollTop = top
}
function onWheel(event: WheelEvent) {
  if (event.deltaY < 0) autoScroll.value = false
}
function onTouchMove(event: TouchEvent) {
  const nextY = event.touches[0]?.clientY
  if (nextY !== undefined) {
    if (nextY > touchY + 2) autoScroll.value = false
    touchY = nextY
  }
}
function onScrollKey(event: KeyboardEvent) {
  if (['ArrowUp', 'PageUp', 'Home'].includes(event.key) || (event.key === ' ' && event.shiftKey)) autoScroll.value = false
}
watch(keyword, (value, previous) => {
  if (value.trim()) {
    // A global keyword search must not silently inherit a previous type/level filter.
    level.value = ''
    category.value = ''
  } else if (previous.trim()) jumpToLatest()
})
watch([level, category], scrollToEnd)
function append(raw: string) {
  if (!raw) return
  entries.value.push(parse(raw))
  scrollToEnd()
}
function disconnect() {
  controller?.abort()
  controller = undefined
  status.value = 'idle'
}
async function connect() {
  if (!streamURL.value) { ElMessage.warning('请输入有效的设备地址或 HTTP / HTTPS 日志接口'); return }
  disconnect()
  const active = new AbortController()
  controller = active
  const sameSource = connectedAddress.value === streamURL.value
  const previousLogs = new Set(sameSource ? entries.value.map(item => item.raw) : [])
  let replaying = false
  connectedAddress.value = streamURL.value
  status.value = 'connecting'
  errorMessage.value = ''
  if (!sameSource) entries.value = []
  replayInfo.value = ''
  autoScroll.value = true
  lastScrollTop = 0
  try { localStorage.setItem(storageKey, address.value.trim()) } catch { /* Private browsing may disable storage. */ }
  let reader: ReadableStreamDefaultReader<Uint8Array> | undefined
  const headerTimeout = window.setTimeout(() => active.abort(new Error('连接超时，请检查设备地址和日志服务')), 15000)
  try {
    const base = String(import.meta.env.VITE_API_BASE_URL || '/api').replace(/\/$/, '')
    const response = await fetch(`${base}/ios-app-logs/stream?url=${encodeURIComponent(connectedAddress.value)}`, { credentials: 'include', signal: active.signal, headers: { Accept: 'text/event-stream' } })
    window.clearTimeout(headerTimeout)
    if (!response.ok) {
      const result = await response.json().catch(() => null)
      throw new Error(result?.error || `日志连接失败 (${response.status})`)
    }
    if (!response.headers.get('content-type')?.includes('text/event-stream') || !response.body) throw new Error('服务未返回实时日志流')
    status.value = 'connected'
    reader = response.body.getReader()
    const decoder = new TextDecoder()
    let pending = ''
    let data: string[] = []
    let skipLF = false
    // Incremental SSE parsing supports split UTF-8, CR/LF/CRLF, comments,
    // multiline data, and multiple events per network chunk.
    function consume(text: string) {
      for (const char of text) {
        if (skipLF && char === '\n') { skipLF = false; continue }
        skipLF = false
        if (char !== '\r' && char !== '\n') { pending += char; continue }
        const line = pending
        pending = ''
        skipLF = char === '\r'
        if (!line) {
          if (data.length) {
            const raw = data.join('\n')
            const cached = raw.match(/Sending\s+(\d+)\s+cached logs/i)
            if (cached) { replaying = true; replayInfo.value = `设备本次回放最近 ${cached[1]} 条缓存日志` }
            if (/Live logs start/i.test(raw)) { replaying = false; previousLogs.clear() }
            // Deduplicate the device's cache replay on reconnect, retaining all
            // live events (including identical messages) and all earlier history.
            if (!(replaying && previousLogs.has(raw))) append(raw)
          }
          data = []
        }
        else if (line === 'data') data.push('')
        else if (line.startsWith('data:')) data.push(line.slice(5).replace(/^ /, ''))
      }
    }
    while (true) {
      const { value, done } = await reader.read()
      if (done) { consume(decoder.decode()); throw new Error('设备已关闭日志连接，请重新连接') }
      consume(decoder.decode(value, { stream: true }))
      if (pending.length + data.reduce((total, line) => total + line.length, 0) > 4 * 1024 * 1024) throw new Error('单条日志超过 4 MB，请缩小设备日志内容后重新连接')
    }
  } catch (error: any) {
    if (controller !== active) return
    status.value = 'error'
    errorMessage.value = active.signal.aborted ? String(active.signal.reason?.message || '连接超时') : (error?.message || '无法连接设备日志服务')
  } finally {
    window.clearTimeout(headerTimeout)
    await reader?.cancel().catch(() => {})
    reader?.releaseLock()
    if (controller === active) { active.abort(); controller = undefined }
  }
}
function clear() { entries.value = []; lastScrollTop = 0 }
function detail(raw: string) {
  const start = raw.indexOf('{')
  if (start >= 0) { try { return raw.slice(0, start) + '\n' + JSON.stringify(JSON.parse(raw.slice(start)), null, 2) } catch { /* Swift descriptions are plain text. */ } }
  return raw
}
function download() {
  const url = URL.createObjectURL(new Blob([filtered.value.map(item => item.raw).join('\n')], { type: 'text/plain;charset=utf-8' }))
  const link = document.createElement('a')
  link.href = url; link.download = `ios-app-${new Date().toISOString().replace(/[:.]/g, '-')}.log`; link.click()
  window.setTimeout(() => URL.revokeObjectURL(url), 1000)
}
onBeforeUnmount(disconnect)
</script>

<template>
  <main class="ios-logs-page">
    <section class="hero">
      <h1><el-icon><Iphone /></el-icon>iOS APP 日志</h1>
      <div class="address-bar">
        <el-input v-model="address" aria-label="iOS 设备日志地址" placeholder="设备 IP:端口 或完整日志接口地址" clearable @keyup.enter="connect"><template #prepend>日志地址</template></el-input>
        <el-button type="primary" :icon="Connection" :loading="status === 'connecting'" @click="connect">{{ status === 'connected' ? '重新连接' : '连接日志' }}</el-button>
        <el-button :disabled="!['connected', 'connecting'].includes(status)" @click="disconnect">断开</el-button>
      </div>
    </section>

    <el-alert v-if="errorMessage && status === 'error'" :title="errorMessage" type="error" show-icon :closable="false" />
    <section class="console-panel">
      <header>
        <div class="console-title"><span class="status-dot" :class="status" /><strong>{{ statusText }}</strong><span>{{ filtered.length }} / {{ entries.length }} 条</span><el-tag v-if="searching" type="info" size="small">全量搜索 · 暂停追踪</el-tag><el-tag v-else-if="!autoScroll" type="warning" size="small">已暂停追踪{{ status === 'connected' ? ' · 持续接收' : '' }}</el-tag></div>
        <div class="filters">
        <el-input v-model="keyword" :prefix-icon="Search" placeholder="搜索关键词、接口地址、类名…" aria-label="搜索日志" clearable />
        <el-select v-model="level" :disabled="searching" placeholder="全部级别" aria-label="日志级别" clearable><el-option v-for="item in ['TRACE', 'DEBUG', 'INFO', 'NOTICE', 'WARN', 'ERROR', 'FAULT', 'FATAL', 'LOG']" :key="item" :label="item" :value="item" /></el-select>
        <el-select v-model="category" :disabled="searching" placeholder="全部日志" aria-label="日志类型" clearable><el-option label="运行日志" value="console" /><el-option label="网络日志" value="network" /></el-select>
        </div>
        <div class="actions"><el-switch v-model="autoScroll" :disabled="searching" active-text="追踪最新日志" @change="scrollToEnd" /><el-button :icon="Delete" :disabled="!entries.length" @click="clear">清空</el-button><el-button :icon="Download" :disabled="!filtered.length" @click="download">导出</el-button></div>
      </header>
      <div class="log-workspace">
      <div ref="logPanel" class="log-list" role="log" aria-label="iOS 实时日志" tabindex="0" @scroll.passive="onScroll" @wheel.passive="onWheel" @touchstart.passive="touchY = $event.touches[0]?.clientY || 0" @touchmove.passive="onTouchMove" @keydown="onScrollKey">
        <div v-if="!filtered.length" class="empty"><el-icon><Iphone /></el-icon><h3>{{ entries.length ? '没有匹配的日志' : '等待日志' }}</h3><p>{{ entries.length ? '调整关键词、级别或类型筛选。' : '在 iOS APP 中启用日志服务，确认与平台处于可访问的网络后连接。' }}</p></div>
        <article v-for="item in filtered" :key="item.id" class="log-entry" :class="item.level.toLowerCase()">
          <div class="log-row"><time><LogSearchText :text="item.time || '—'" :keyword="keyword" /></time><span class="level"><LogSearchText :text="item.level" :keyword="keyword" /></span><span class="log-kind">{{ item.category === 'network' ? '网络日志' : '运行日志' }}</span><LogMessage :text="item.body" :keyword="keyword" @expand="autoScroll = false" /></div>
        </article>
      </div>
      <el-button v-if="!autoScroll && !searching && entries.length" class="jump-latest" type="primary" :icon="Bottom" @click="jumpToLatest">跳转到最新日志</el-button>
      </div>
      <footer><span>本次会话全量保留 · {{ replayInfo || '首次连接仅能读取设备仍保留的缓存及后续实时日志' }}</span><span>{{ connectedAddress || '尚未连接设备' }}</span></footer>
    </section>
  </main>
</template>

<style scoped>
.ios-logs-page{display:flex;flex-direction:column;gap:12px;height:100%;min-height:480px;padding:0;box-sizing:border-box;color:#172033}.hero{display:flex;align-items:center;gap:24px;flex-shrink:0;padding:14px 18px;border:1px solid #dce8f4;border-radius:14px;background:linear-gradient(120deg,#fff,#eef8ff)}.hero h1{display:flex;align-items:center;gap:9px;flex-shrink:0;margin:0;font-size:20px;line-height:1.4;letter-spacing:-.02em}.hero h1>.el-icon{color:#0284c7;font-size:22px}.address-bar{display:flex;align-items:center;flex:1;min-width:0;gap:10px;margin:0}.address-bar>.el-input{flex:1}.console-panel{display:flex;flex-direction:column;flex:1;min-height:0;margin-top:0;border:1px solid #e2e8f0;background:#fff;border-radius:16px;overflow:hidden}.console-panel header{display:flex;align-items:center;justify-content:space-between;gap:12px;padding:10px 16px;flex-shrink:0;flex-wrap:wrap}.console-title,.actions{display:flex;align-items:center;gap:12px;flex-wrap:wrap}.console-title strong{font-size:13px}.console-title>span:not(.status-dot){color:#64748b;font-size:12px}.status-dot{width:8px;height:8px;border-radius:50%;background:#94a3b8}.status-dot.connected{background:#10b981;box-shadow:0 0 0 4px #10b98119}.status-dot.connecting{background:#f59e0b}.status-dot.error{background:#ef4444}.filters{display:grid;grid-template-columns:minmax(220px,1fr) 150px 150px;gap:10px;padding:0 16px 10px;flex-shrink:0}.log-list{height:100%;min-height:0;overflow:auto;overflow-anchor:none;scroll-behavior:auto;background:#0f172a;color:#dbe5f3;font-family:ui-monospace,SFMono-Regular,Menlo,monospace}.log-entry{border-bottom:1px solid #ffffff0b}.log-row{display:grid;grid-template-columns:102px 65px 64px minmax(0,1fr);gap:12px;align-items:baseline;width:100%;padding:9px 16px;text-align:left;border:0;background:transparent;color:inherit;font:inherit;font-size:12px;line-height:1.6}.log-workspace{position:relative;flex:1;min-height:0}.jump-latest{position:fixed;right:40px;bottom:28px;z-index:3001;box-shadow:0 5px 20px #0004}.log-row time{color:#94a3b8}.level{color:#94a3b8;font-size:10px;font-weight:700}.debug .level{color:#4ade80}.info .level{color:#60a5fa}.warn .level,.notice .level{color:#fbbf24}.error .level,.fatal .level,.fault .level{color:#f87171}.log-kind{color:#64748b;font-size:10px}.log-entry pre{min-width:0;margin:0;white-space:pre-wrap;overflow-wrap:anywhere;font:inherit}.log-row time,.level,.log-kind{white-space:nowrap}.console-panel footer{display:flex;justify-content:space-between;gap:12px;flex-shrink:0;padding:8px 16px;color:#64748b;font-size:11px;overflow-wrap:anywhere}.empty{text-align:center;padding:90px 20px;color:#94a3b8;font-family:inherit}.empty>.el-icon{font-size:36px}.empty h3{font-size:15px}.empty p{font-size:12px}.actions>.el-button+.el-button{margin-left:0}@media(max-width:800px){.ios-logs-page{gap:10px;min-height:520px}.hero{align-items:stretch;flex-direction:column;gap:10px;padding:12px 14px}.hero h1{font-size:18px}.address-bar{flex-wrap:wrap}.address-bar>.el-input{flex-basis:100%}.filters{grid-template-columns:1fr 1fr}.filters>.el-input{grid-column:1/-1}.log-row{grid-template-columns:85px 46px 54px minmax(0,1fr);gap:6px;padding:8px;font-size:11px}.console-panel footer{flex-direction:column}.jump-latest{right:12px;bottom:12px}}
.hero { padding-block: 8px; }
.console-panel header { column-gap: 16px; row-gap: 10px; }
.console-title { flex: 0 1 auto; gap: 8px; }
.console-panel .filters { flex: 1 1 400px; min-width: 0; grid-template-columns: minmax(160px, 1fr) 112px 112px; gap: 8px; padding: 0; }
.actions { flex: 0 0 auto; gap: 10px; }
@media (max-width: 800px) {
  .hero { padding-block: 8px; }
  .console-panel .filters { flex-basis: 100%; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); }
}
</style>
