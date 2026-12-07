<script setup lang="ts">
import { shallowRef, watch } from 'vue'
import type { CapturePreview } from '@/api/networkCapture'
import type { CaptureMessageRef } from '../debugTypes'
const props = defineProps<{ messages: CaptureMessageRef[]; preview?: CapturePreview; loading: boolean }>()
const emit = defineEmits<{ load: [index: number] }>()
const selected = shallowRef(-1)
watch(() => props.messages, () => { selected.value = -1 })
function load(index: number) { selected.value = index; emit('load', index) }
</script>
<template>
 <section class="message-list">
  <p class="message-note">消息独立保存，不转成 HTTP。正文按需读取，二进制以 Base64 预览。</p>
  <el-table :data="messages" max-height="300" empty-text="暂无已记录消息">
   <el-table-column label="方向" width="110"><template #default="{row}">{{ row.from_client ? '客户端 → 服务端' : '服务端 → 客户端' }}</template></el-table-column>
   <el-table-column label="时间" min-width="130"><template #default="{row}">{{ new Date(row.timestamp * 1000).toLocaleTimeString() }}</template></el-table-column>
   <el-table-column prop="raw_bytes" label="字节" width="80" /><el-table-column prop="state" label="保存状态" width="110" />
   <el-table-column label="查看" width="90"><template #default="{row,$index}"><el-button size="small" text :disabled="!row.artifact_id || loading" @click="load($index)">读取</el-button></template></el-table-column>
  </el-table>
  <p v-if="selected >= 0" class="message-note">消息 {{ selected + 1 }}{{ loading ? ' · 读取中' : '' }}</p>
  <pre v-if="preview" class="message-body">{{ preview.text || preview.base64 || (preview.state === 'complete' ? '空消息' : '消息正文未保存') }}</pre>
  <el-alert v-if="preview?.truncated" title="仅预览前64 KiB，完整消息请读取原生归档。" type="info" :closable="false" />
 </section>
</template>
<style scoped>
.message-note { font-size: 12px; color: var(--el-text-color-secondary); line-height: 1.8; }
.message-body { max-height: 300px; overflow: auto; white-space: pre-wrap; overflow-wrap: anywhere; font-size: 12px; line-height: 1.8; padding: 12px; border-radius: 8px; background: var(--el-fill-color-light); }
</style>
