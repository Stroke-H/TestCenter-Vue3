<script setup lang="ts">
import { computed, nextTick, shallowRef, useTemplateRef } from 'vue'
import { Search } from '@element-plus/icons-vue'
import type { CaptureFlow } from '@/api/networkCapture'
import { methodClass, parseFlowUrl, statusTagType } from '../utils/flowHelpers'

const query = defineModel<string>('query', { required: true })
const kind = defineModel<string>('kind', { required: true })
const props = defineProps<{
 flows: CaptureFlow[]
 total: number
 page: number
 loading: boolean
 selectedFlowID?: string
}>()
defineEmits<{ search: []; pageChange: [page: number]; select: [flow: CaptureFlow] }>()

type QuickFilter = 'all' | '2xx' | '4xx5xx' | 'error' | 'ws'
const quickFilter = shallowRef<QuickFilter>('all')
const selectedHost = shallowRef('')
const methodFilter = shallowRef('')
const hostRailOpen = shallowRef(true)
const hostSearchOpen = shallowRef(false)
const hostQuery = shallowRef('')
const hostSearchInput = useTemplateRef<{ focus?: () => void }>('hostSearchInput')

const enrichedFlows = computed(() =>
 props.flows.map(flow => {
  const parsed = parseFlowUrl(flow.url || '')
  return { ...flow, host: parsed.host, pathWithQuery: parsed.pathWithQuery, isHttps: parsed.isHttps }
 })
)

const hostGroups = computed(() => {
 const counts = new Map<string, number>()
 for (const item of enrichedFlows.value) {
  if (!item.host || item.host === '—') continue
  counts.set(item.host, (counts.get(item.host) || 0) + 1)
 }
 return [...counts.entries()].sort((a, b) => b[1] - a[1])
})

const filteredHostGroups = computed(() => {
 const q = hostQuery.value.trim().toLowerCase()
 if (!q) return hostGroups.value
 return hostGroups.value.filter(([host]) => host.toLowerCase().includes(q))
})

async function toggleHostSearch() {
 hostSearchOpen.value = !hostSearchOpen.value
 if (hostSearchOpen.value) {
  await nextTick()
  hostSearchInput.value?.focus?.()
 } else {
  hostQuery.value = ''
 }
}

const filteredFlows = computed(() => {
 return enrichedFlows.value.filter(item => {
  if (selectedHost.value && item.host !== selectedHost.value) return false
  if (methodFilter.value && (item.method || '').toUpperCase() !== methodFilter.value) return false
  switch (quickFilter.value) {
   case '2xx':
    return !item.error && (item.response_status ?? 0) >= 200 && (item.response_status ?? 0) < 300
   case '4xx5xx':
    return (item.response_status ?? 0) >= 400
   case 'error':
    return !!item.error
   case 'ws':
    return item.has_websocket
   default:
    return true
  }
 })
})

function formatTime(ts?: number): string {
 if (!ts) return '—'
 const ms = ts > 1e12 ? ts : ts * 1000
 const date = new Date(ms)
 if (Number.isNaN(date.getTime())) return '—'
 return date.toTimeString().slice(0, 8)
}

function protocolLabel(row: { kind: string; has_websocket: boolean; isHttps: boolean }): string {
 if (row.has_websocket) return 'WS'
 if (row.kind === 'http' && row.isHttps) return 'HTTPS'
 return (row.kind || 'http').toUpperCase()
}

function toggleHost(host: string) {
 selectedHost.value = selectedHost.value === host ? '' : host
}
</script>

<template>
 <section class="flow-workbench" aria-label="抓包协议流水">
  <header class="flow-toolbar">
   <div class="toolbar-primary">
    <el-button size="small" text class="rail-toggle" :aria-pressed="hostRailOpen" @click="hostRailOpen = !hostRailOpen">
     域名栏 {{ hostGroups.length ? `(${hostGroups.length})` : '' }}
    </el-button>
    <el-input
     v-model="query"
     size="small"
     clearable
     maxlength="200"
     placeholder="搜索 URL / 路径 / 域名 (Enter 查询)"
     aria-label="搜索流量地址"
     class="flow-search"
     @keyup.enter="$emit('search')"
     @clear="$emit('search')"
    />
    <el-select v-model="kind" size="small" placeholder="协议" aria-label="流量协议" class="flow-kind" @change="$emit('search')">
     <el-option label="全部协议" value="" />
     <el-option v-for="protocol in ['http', 'dns', 'tcp', 'udp', 'unknown']" :key="protocol" :label="protocol.toUpperCase()" :value="protocol" />
    </el-select>
    <el-select v-model="methodFilter" size="small" clearable placeholder="方法" aria-label="请求方法" class="flow-method">
     <el-option v-for="m in ['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'OPTIONS', 'HEAD']" :key="m" :label="m" :value="m" />
    </el-select>
    <el-button size="small" type="primary" plain :loading="loading" @click="$emit('search')">查询</el-button>
   </div>
   <div class="toolbar-pills" role="group" aria-label="状态快速筛选">
    <button
     v-for="pill in ([
      ['all', '全部'],
      ['2xx', '2xx'],
      ['4xx5xx', '4xx/5xx'],
      ['error', '异常/TLS'],
      ['ws', 'WS'],
     ] as const)"
     :key="pill[0]"
     type="button"
     class="quick-pill"
     :class="{ 'is-active': quickFilter === pill[0] }"
     @click="quickFilter = pill[0]"
    >
     {{ pill[1] }}
    </button>
    <span v-if="selectedHost" class="active-host-chip">
     Host: {{ selectedHost }}
     <button type="button" class="chip-clear" aria-label="清除域名筛选" @click="selectedHost = ''">×</button>
    </span>
   </div>
  </header>

  <div class="flow-stage">
   <aside v-if="hostRailOpen" class="host-rail" aria-label="按域名过滤">
    <div class="rail-header">
     <span>已捕获域名</span>
     <div class="rail-header-actions">
      <button v-if="selectedHost" type="button" class="rail-reset" @click="selectedHost = ''">全部</button>
      <el-button
       size="small"
       text
       :type="hostSearchOpen || hostQuery ? 'primary' : 'default'"
       :icon="Search"
       class="rail-search-btn"
       aria-label="搜索已捕获域名"
       :aria-pressed="hostSearchOpen"
       title="按关键字搜索域名"
       @click="toggleHostSearch"
      />
     </div>
    </div>
    <div v-if="hostSearchOpen" class="rail-search-box">
     <el-input
      ref="hostSearchInput"
      v-model="hostQuery"
      size="small"
      clearable
      maxlength="120"
      placeholder="输入域名关键字"
      aria-label="域名关键字搜索"
     />
    </div>
    <div class="host-list">
     <button
      v-for="[host, count] in filteredHostGroups"
      :key="host"
      type="button"
      class="host-item"
      :class="{ 'is-active': selectedHost === host }"
      :title="host"
      @click="toggleHost(host)"
     >
      <span class="host-name">{{ host }}</span>
      <span class="host-count">{{ count }}</span>
     </button>
     <div v-if="!filteredHostGroups.length" class="host-empty">{{ hostQuery.trim() ? '没有匹配的域名' : '等待抓包域名…' }}</div>
    </div>
   </aside>

   <div class="table-wrap">
    <el-table
     v-loading="loading"
     :data="filteredFlows"
     row-key="id"
     height="100%"
     size="small"
     highlight-current-row
     :row-class-name="({ row }: { row: CaptureFlow }) => (row.id === selectedFlowID ? 'is-selected-flow' : row.error ? 'is-error-flow' : '')"
     empty-text="暂无流量。启动抓包并在手机/本机配置好代理后，协议请求将实时显示在这里。"
     @row-click="(row: CaptureFlow) => $emit('select', row)"
    >
     <el-table-column label="时间" width="76">
      <template #default="{ row }">
       <span class="mono-dim">{{ formatTime(row.started_at) }}</span>
      </template>
     </el-table-column>
     <el-table-column label="协议" width="72">
      <template #default="{ row }">
       <span class="proto-badge" :class="row.has_websocket ? 'is-ws' : row.isHttps ? 'is-https' : 'is-plain'">
        {{ protocolLabel(row) }}
       </span>
      </template>
     </el-table-column>
     <el-table-column label="方法" width="76">
      <template #default="{ row }">
       <span class="method-badge" :class="methodClass(row.method)">{{ row.method || '—' }}</span>
      </template>
     </el-table-column>
     <el-table-column label="状态" width="72">
      <template #default="{ row }">
       <el-tag size="small" effect="light" :type="statusTagType(row)">
        {{ row.error ? 'ERR' : row.response_status || '…' }}
       </el-tag>
      </template>
     </el-table-column>
     <el-table-column prop="host" label="域名 (Host)" width="195" show-overflow-tooltip>
      <template #default="{ row }">
       <span class="flow-host">{{ row.host }}</span>
      </template>
     </el-table-column>
     <el-table-column label="请求路径 / 目标" min-width="260" show-overflow-tooltip>
      <template #default="{ row }">
       <button type="button" class="flow-open" :title="row.error || row.url || row.id" @click.stop="$emit('select', row)">
        <span class="flow-path">{{ row.pathWithQuery }}</span>
        <span v-if="row.error" class="flow-err-inline">{{ row.error }}</span>
       </button>
      </template>
     </el-table-column>
     <el-table-column label="消息" width="58" align="right">
      <template #default="{ row }">
       <span class="mono-dim">{{ row.message_count ?? '—' }}</span>
      </template>
     </el-table-column>
    </el-table>
   </div>
  </div>

  <footer class="flow-footer">
   <span class="footer-stats">
    显示 {{ filteredFlows.length }} / 当前页 {{ flows.length }} 条 · 累计 {{ total }} 条（每页 50 条）
   </span>
   <el-pagination
    small
    layout="prev, pager, next"
    :total="total"
    :page-size="50"
    :current-page="page"
    @current-change="$emit('pageChange', $event)"
   />
  </footer>
 </section>
</template>

<style scoped>
.flow-workbench {
 display: flex;
 flex-direction: column;
 min-width: 0;
 min-height: 0;
 height: 100%;
 container-type: inline-size;
 border: 1px solid var(--el-border-color-light);
 border-radius: 12px;
 background: var(--el-bg-color);
 overflow: hidden;
}
.flow-toolbar {
 display: flex;
 flex-wrap: wrap;
 align-items: center;
 justify-content: space-between;
 gap: 8px 12px;
 padding: 8px 12px;
 border-bottom: 1px solid var(--el-border-color-lighter);
 background: var(--el-fill-color-blank);
}
.toolbar-primary {
 display: flex;
 flex: 1 1 420px;
 flex-wrap: wrap;
 align-items: center;
 gap: 8px;
 min-width: 0;
}
.rail-toggle {
 padding: 4px 8px;
 font-size: 12px;
}
.flow-search {
 flex: 1 1 200px;
 min-width: 150px;
}
.flow-kind {
 width: 102px;
}
.flow-method {
 width: 92px;
}
.toolbar-pills {
 display: flex;
 flex-wrap: wrap;
 align-items: center;
 gap: 5px;
}
.quick-pill {
 padding: 3px 9px;
 border: 1px solid var(--el-border-color-light);
 border-radius: 999px;
 background: var(--el-fill-color-lighter);
 color: var(--el-text-color-secondary);
 font-size: 11px;
 cursor: pointer;
 transition: border-color 0.15s, color 0.15s, background-color 0.15s;
}
.quick-pill:hover {
 color: var(--el-color-primary);
 border-color: var(--el-color-primary-light-5);
}
.quick-pill.is-active {
 color: var(--el-color-primary);
 border-color: var(--el-color-primary-light-3);
 background: var(--el-color-primary-light-9);
 font-weight: 600;
}
.active-host-chip {
 display: inline-flex;
 align-items: center;
 gap: 4px;
 padding: 2px 8px;
 border-radius: 999px;
 background: var(--el-color-info-light-9);
 color: var(--el-text-color-regular);
 font-size: 11px;
}
.chip-clear {
 border: 0;
 background: transparent;
 color: inherit;
 cursor: pointer;
 padding: 0 2px;
 font-size: 13px;
 line-height: 1;
}
.flow-stage {
 display: flex;
 flex: 1;
 min-height: 0;
 min-width: 0;
}
.host-rail {
 width: 188px;
 flex-shrink: 0;
 display: flex;
 flex-direction: column;
 border-right: 1px solid var(--el-border-color-lighter);
 background: var(--el-fill-color-lighter);
 min-height: 0;
}
.rail-header {
 display: flex;
 align-items: center;
 justify-content: space-between;
 padding: 8px 10px;
 font-size: 11px;
 font-weight: 600;
 color: var(--el-text-color-secondary);
 border-bottom: 1px solid var(--el-border-color-lighter);
}
.rail-reset {
 border: 0;
 background: transparent;
 color: var(--el-color-primary);
 font-size: 11px;
 cursor: pointer;
}
.rail-header-actions {
 display: inline-flex;
 align-items: center;
 gap: 2px;
}
.rail-search-btn {
 padding: 2px 4px;
 height: auto;
}
.rail-search-box {
 padding: 6px;
 border-bottom: 1px solid var(--el-border-color-lighter);
 background: var(--el-bg-color);
}
.host-list {
 flex: 1;
 overflow-y: auto;
 padding: 4px;
 display: flex;
 flex-direction: column;
 gap: 2px;
}
.host-item {
 display: flex;
 align-items: center;
 justify-content: space-between;
 gap: 6px;
 width: 100%;
 padding: 5px 8px;
 border: 0;
 border-radius: 6px;
 background: transparent;
 color: var(--el-text-color-regular);
 font-size: 12px;
 text-align: left;
 cursor: pointer;
}
.host-item:hover {
 background: var(--el-fill-color);
}
.host-item.is-active {
 background: var(--el-color-primary-light-9);
 color: var(--el-color-primary);
 font-weight: 500;
}
.host-name {
 min-width: 0;
 overflow: hidden;
 text-overflow: ellipsis;
 white-space: nowrap;
}
.host-count {
 flex-shrink: 0;
 font-size: 11px;
 color: var(--el-text-color-secondary);
 font-variant-numeric: tabular-nums;
}
.host-empty {
 padding: 14px 8px;
 font-size: 11px;
 color: var(--el-text-color-placeholder);
 text-align: center;
}
.table-wrap {
 flex: 1;
 min-width: 0;
 min-height: 0;
}
.table-wrap :deep(.el-table) {
 font-size: 12px;
}
.table-wrap :deep(.el-table__row) {
 cursor: pointer;
}
.table-wrap :deep(.el-table__row.is-selected-flow > td.el-table__cell) {
 background: var(--el-color-primary-light-9);
}
.table-wrap :deep(.el-table__row.is-error-flow > td.el-table__cell) {
 background: color-mix(in srgb, var(--el-color-danger-light-9) 65%, transparent);
}
.mono-dim {
 font-family: var(--el-font-family-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
 font-size: 11px;
 color: var(--el-text-color-secondary);
 font-variant-numeric: tabular-nums;
}
.proto-badge {
 display: inline-block;
 padding: 1px 6px;
 border-radius: 4px;
 font-size: 10px;
 font-weight: 600;
 font-family: var(--el-font-family-mono, monospace);
}
.proto-badge.is-https {
 background: var(--el-color-success-light-9);
 color: var(--el-color-success-dark-2);
}
.proto-badge.is-ws {
 background: var(--el-color-primary-light-9);
 color: var(--el-color-primary);
}
.proto-badge.is-plain {
 background: var(--el-fill-color);
 color: var(--el-text-color-secondary);
}
.method-badge {
 font-family: var(--el-font-family-mono, ui-monospace, monospace);
 font-size: 11px;
 font-weight: 700;
}
.method-badge.is-get {
 color: var(--el-color-success-dark-2);
}
.method-badge.is-post {
 color: var(--el-color-warning-dark-2);
}
.method-badge.is-put {
 color: var(--el-color-primary);
}
.method-badge.is-delete {
 color: var(--el-color-danger);
}
.method-badge.is-other {
 color: var(--el-text-color-secondary);
}
.flow-host {
 font-weight: 500;
 color: var(--el-text-color-primary);
}
.flow-open {
 display: flex;
 align-items: center;
 gap: 8px;
 width: 100%;
 min-width: 0;
 padding: 1px 0;
 border: 0;
 background: transparent;
 color: var(--el-text-color-regular);
 font: inherit;
 text-align: left;
 cursor: pointer;
}
.flow-path {
 min-width: 0;
 overflow: hidden;
 text-overflow: ellipsis;
 white-space: nowrap;
 font-family: var(--el-font-family-mono, ui-monospace, monospace);
}
.flow-err-inline {
 flex-shrink: 0;
 max-width: 220px;
 overflow: hidden;
 text-overflow: ellipsis;
 white-space: nowrap;
 font-size: 11px;
 color: var(--el-color-danger);
}
.flow-open:focus-visible,
.quick-pill:focus-visible,
.host-item:focus-visible {
 outline: 2px solid var(--el-color-primary);
 outline-offset: -1px;
}
.flow-footer {
 padding: 6px 12px;
 border-top: 1px solid var(--el-border-color-lighter);
 display: flex;
 flex-wrap: wrap;
 align-items: center;
 justify-content: space-between;
 gap: 8px;
 font-size: 11px;
 color: var(--el-text-color-secondary);
 background: var(--el-fill-color-blank);
}
@container (max-width: 660px) {
 .host-rail {
  display: none;
 }
}
@media (max-width: 900px) {
 .host-rail {
  display: none;
 }
}
</style>
