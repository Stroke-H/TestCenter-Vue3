<script setup lang="ts">
import { computed } from 'vue'
import { useCaptureNativeGateway } from '../composables/useCaptureNativeGateway'
const props = defineProps<{ sessionID: string; ready: boolean; active: boolean; interactive: boolean }>()
const available = computed(() => props.ready && props.interactive)
const { busy, error, open } = useCaptureNativeGateway(() => ({ sessionID: props.sessionID, ready: available.value, active: props.active }))
const hint = computed(() => !props.ready ? '等待隔离运行时与新后端就绪' : !props.interactive ? 'mitmdump没有原生Web页面，请创建交互式会话；不会启动第二个引擎' : !props.active ? '请先启动交互式会话' : '独立窗口连接当前同一引擎；编辑影响本次会话，原始归档保留')
</script>
<template>
 <div class="native-gateway"><el-button size="small" type="primary" plain :disabled="!available || !active || !sessionID" :loading="busy" :title="hint" @click="open">原生专家视图 ↗</el-button><span v-if="error" class="native-error" role="alert">{{ error }}</span></div>
</template>
<style scoped>
.native-gateway { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; min-width: 0; }
.native-error { font-size: 12px; line-height: 1.7; color: var(--el-color-danger); overflow-wrap: anywhere; }
</style>
