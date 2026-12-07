<script setup lang="ts">
import { computed, shallowRef } from 'vue'
import type { CaptureDetail, CaptureHeader } from '@/api/networkCapture'
import CaptureBodyDiff from './CaptureBodyDiff.vue'
const visible = defineModel<boolean>({ required: true })
const props = defineProps<{ baseline?: CaptureDetail; current?: CaptureDetail; sessionID:string }>()
const changedOnly = shallowRef(true)
function headers(value: CaptureHeader[] = []) {
 const result = new Map<string,string[]>()
 for (const item of value) { const key = item.name.toLowerCase(); result.set(key, [...(result.get(key) || []), item.value]) }
 return result
}
const rows = computed(() => {
 if (!props.baseline || !props.current) return []
 const before = props.baseline, after = props.current
 const items: { field: string; before: string; after: string; changed: boolean }[] = []
 const add = (field: string, left: unknown, right: unknown) => { const a = String(left ?? '—'), b = String(right ?? '—'); items.push({ field, before: a, after: b, changed: a !== b }) }
 add('方法',before.method,after.method); add('URL',before.url,after.url); add('响应状态',before.response_status,after.response_status); add('错误',before.error,after.error)
 for (const side of ['request','response'] as const) {
  const a = headers(before[side === 'request' ? 'request_headers' : 'response_headers']), b = headers(after[side === 'request' ? 'request_headers' : 'response_headers'])
  for (const name of new Set([...a.keys(),...b.keys()])) add((side === 'request' ? '请求 / ' : '响应 / ') + name, a.get(name)?.join('\n'), b.get(name)?.join('\n'))
  const left = before[side === 'request' ? 'request_body' : 'response_body'], right = after[side === 'request' ? 'request_body' : 'response_body']
  add(side + ' / 正文 SHA-256',left?.sha256,right?.sha256); add(side + ' / 原始字节',left?.raw_bytes,right?.raw_bytes); add(side + ' / 保存状态',left?.state,right?.state)
 }
 return items
})
const visibleRows = computed(() => (changedOnly.value ? rows.value.filter(item => item.changed) : rows.value).slice(0,200))
</script>
<template>
 <el-dialog v-model="visible" title="流量差异对比" width="min(1100px,96vw)">
  <div class="diff-toolbar"><span>元信息、重复 Headers 和正文摘要对比，不自动加载大正文。</span><el-checkbox v-model="changedOnly">仅显示变化</el-checkbox></div>
  <el-table :data="visibleRows" max-height="480" empty-text="没有发现变化">
   <el-table-column prop="field" label="字段" min-width="170" />
   <el-table-column label="基准" min-width="260"><template #default="{row}"><pre class="diff-value">{{ row.before }}</pre></template></el-table-column>
   <el-table-column label="当前" min-width="260"><template #default="{row}"><pre class="diff-value" :class="{changed:row.changed}">{{ row.after }}</pre></template></el-table-column>
  </el-table>
  <p class="diff-note">最多显示200项；正文摘要缺失不表示正文相同，完整原始数据以各会话归档为准。</p>
  <CaptureBodyDiff v-if="visible && baseline && current && baseline.kind==='http' && current.kind==='http'" :session-i-d="sessionID" :before="baseline" :after="current" />
 </el-dialog>
</template>
<style scoped>
.diff-toolbar { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 12px; font-size: 12px; color: var(--el-text-color-secondary); margin-bottom: 12px; }
.diff-value { margin: 0; padding: 8px; max-height: 150px; overflow: auto; white-space: pre-wrap; overflow-wrap: anywhere; font-size: 12px; line-height: 1.7; border-radius: 6px; }
.diff-value.changed { background: var(--el-color-warning-light-9); color: var(--el-color-warning-dark-2); }
.diff-note { color: var(--el-text-color-secondary); font-size: 12px; line-height: 1.8; }
</style>
