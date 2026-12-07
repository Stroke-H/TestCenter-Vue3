<script setup lang="ts">
import { captureStateLabels, type CaptureSession } from '@/api/networkCapture'
defineProps<{ sessions: CaptureSession[]; selectedID: string; canOperate: boolean; busy: boolean }>()
defineEmits<{ select: [id: string]; create: [] }>()
</script>
<template>
 <aside class="session-panel" aria-labelledby="capture-session-title">
  <header class="session-heading"><h2 id="capture-session-title">我的会话</h2><el-button v-if="canOperate" size="small" :disabled="busy" @click="$emit('create')">新建</el-button></header>
  <p class="session-note">只展示当前账号的采集记录</p>
  <div class="session-list">
   <button v-for="session in sessions" :key="session.id" type="button" class="session-item" :class="{ active: selectedID === session.id }" :aria-pressed="selectedID === session.id" @click="$emit('select', session.id)">
    <span class="session-name">{{ session.name }}</span><span class="session-meta"><span>{{ captureStateLabels[session.state] || session.state }}</span><span>{{ session.flow_count }} 条</span></span>
    <time class="session-time">{{ new Date(session.created_at).toLocaleString() }}</time>
   </button>
   <el-empty v-if="!sessions.length" :image-size="55" description="暂无抓包会话" />
  </div>
 </aside>
</template>
<style scoped>
.session-panel { min-width: 0; border: 1px solid var(--el-border-color-light); border-radius: 14px; padding: 16px; background: var(--el-bg-color); }
.session-heading { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.session-heading h2 { font-size: 14px; margin: 0; }
.session-note { font-size: 11px; color: var(--el-text-color-secondary); margin: 8px 0 16px; }
.session-list { display: grid; gap: 8px; max-height: 680px; overflow: auto; }
.session-item { width: 100%; text-align: left; padding: 12px; border: 1px solid transparent; border-radius: 9px; background: var(--el-fill-color-lighter); color: var(--el-text-color-primary); cursor: pointer; font: inherit; }
.session-item.active { border-color: var(--el-color-primary-light-7); background: var(--el-color-primary-light-9); }
.session-item:focus-visible { outline: 2px solid var(--el-color-primary); outline-offset: -2px; }
.session-name { display: block; font-weight: 500; font-size: 13px; overflow-wrap: anywhere; }
.session-meta { display: flex; justify-content: space-between; gap: 8px; font-size: 11px; color: var(--el-text-color-secondary); margin-top: 8px; }
.session-time { display: block; margin-top: 6px; font-size: 10px; color: var(--el-text-color-secondary); }
@media(max-width:900px) { .session-list { max-height: 240px; } }
</style>
