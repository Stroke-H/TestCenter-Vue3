<script setup lang="ts">
import { computed, shallowRef, watch } from 'vue'
import { useCaptureInspection } from '../composables/useCaptureInspection'
const props = defineProps<{ sessionID: string; flowID?: string; active: boolean; ready: boolean }>()
const open = shallowRef(false)
const { data, busy, error, load } = useCaptureInspection(() => ({ sessionID: props.sessionID, flowID: props.flowID || '', active: props.active, ready: props.ready, open: open.value }))
watch(() => [props.sessionID, props.flowID], () => { open.value = false })
const inventories = computed(() => data.value ? [
 { label: '原生命令名称（不执行）', value: data.value.commands },
 { label: '内容视图名称（不自动解析正文）', value: data.value.contentviews },
 { label: '原生选项名称（仅白名单展示值）', value: data.value.option_names }
] : [])
const timestamp = computed(() => data.value ? new Date(data.value.captured_at * 1000).toLocaleString() : '')
const options = computed(() => JSON.stringify(data.value?.options, null, 2))
const connections = computed(() => data.value?.flow ? [
 { label: '客户端连接', text: JSON.stringify(data.value.flow.client, null, 2) },
 { label: '上游连接', text: JSON.stringify(data.value.flow.server, null, 2) }
] : [])
function show() { open.value = true; void load() }
</script>
<template>
 <el-button size="small" :disabled="!ready || !active || !sessionID" :title="!ready ? '等待后端加载原生检查接口' : !active ? '仅当前采集进程可读取；历史数据请下载原生归档' : '按需读取同一引擎，不执行命令或改写选项'" @click="show">{{ flowID ? '连接 / TLS 检查' : '原生专家检查' }}</el-button>
 <el-dialog v-model="open" title="原生专家检查 · 只读" width="min(960px, 94vw)" destroy-on-close>
  <section class="inspection" aria-label="原生引擎只读检查" :aria-busy="busy">
   <p class="inspection-note">读取当前会话的同一代理进程；命令与内容视图仅列名称。不开放原生脚本、任意文件、选项写入或 Web 管理端口；不读取私钥、认证配置或正文。</p>
   <el-alert v-if="!active" title="会话已停止，当前进程检查不可用。历史流量仍可在工作台和原生归档查看。" type="info" :closable="false" />
   <el-alert v-if="error" :title="error" type="error" :closable="false" />
   <div class="inspection-toolbar"><span>{{ busy ? '正在读取…' : timestamp ? '快照时间：' + timestamp : '尚无检查结果' }}</span><el-button size="small" :loading="busy" :disabled="!active || !ready" @click="load">重新读取</el-button></div>
   <template v-if="data">
    <div class="inspection-summary"><el-tag size="small">mitmproxy {{ data.version }}</el-tag><el-tag size="small" :type="data.rules_match ? 'success' : 'danger'">{{ data.rules_match ? '运行规则与平台一致' : '规则不一致 · 未覆盖' }}</el-tag><span>进程修订 {{ data.revision }} / 数据库 {{ data.stored_revision }}</span></div>
    <p class="inspection-digest">启动规则 SHA-256：{{ data.rules_sha256 }}</p>
    <el-alert v-if="!data.rules_match" title="检测到启动规则与平台配置不一致。此检查不会覆盖任何配置，请停止后复制新会话核对。" type="warning" :closable="false" />
    <el-alert v-if="data.native_configuration?.changed" title="原生临时配置已调整，与启动规则分开管理；不会自动写回平台规则，复制会话也不会带入这些临时调整。" type="warning" :closable="false" />
    <p v-if="data.native_configuration" class="inspection-digest">原生配置修订 {{ data.native_configuration.revision }} · SHA-256 {{ data.native_configuration.sha256 }}</p>
    <h3 class="inspection-title">当前安全选项白名单</h3><pre class="inspection-code" tabindex="0" aria-label="当前安全选项值">{{ options }}</pre>
    <div v-if="data.flow" class="inspection-summary"><strong>{{ data.flow.type.toUpperCase() }}</strong><span>已改写：{{ data.flow.modified ? '是' : '否' }} · 已拦截：{{ data.flow.intercepted ? '是' : '否' }} · 重放：{{ data.flow.replay || '否' }}</span></div>
    <div v-if="connections.length" class="inspection-connections"><section v-for="item in connections" :key="item.label"><h3 class="inspection-title">{{ item.label }}</h3><pre class="inspection-code" tabindex="0" :aria-label="item.label">{{ item.text }}</pre></section></div>
    <details v-for="item in inventories" :key="item.label" class="inspection-inventory"><summary>{{ item.label }} · {{ item.value.total }}</summary><p v-if="item.value.limited" class="inspection-note">清单或名称已截断（最多200项、名称96字符）。</p><div class="inspection-names"><code v-for="(name,index) in item.value.items" :key="index">{{ name }}</code></div></details>
   </template>
  </section>
  <template #footer><el-button @click="open = false">关闭</el-button></template>
 </el-dialog>
</template>
<style scoped>
.inspection { min-width: 0; max-height: 65vh; overflow: auto; }
.inspection-note { margin: 0 0 14px; font-size: 12px; line-height: 1.8; color: var(--el-text-color-secondary); }
.inspection-toolbar, .inspection-summary { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; margin: 12px 0; font-size: 12px; }
.inspection-toolbar { justify-content: space-between; }
.inspection-digest { font-size: 11px; overflow-wrap: anywhere; color: var(--el-text-color-secondary); }
.inspection-title { margin: 16px 0 8px; font-size: 13px; font-weight: 500; }
.inspection-code { margin: 0; padding: 12px; max-height: 300px; overflow: auto; white-space: pre-wrap; overflow-wrap: anywhere; font-size: 12px; line-height: 1.7; border-radius: 8px; background: var(--el-fill-color-light); }
.inspection-connections { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 14px; }
.inspection-connections > section { min-width: 0; }
.inspection-inventory { margin-top: 12px; padding: 12px; border: 1px solid var(--el-border-color-light); border-radius: 8px; }
.inspection-inventory summary { cursor: pointer; font-size: 12px; line-height: 1.8; }
.inspection-names { display: flex; flex-wrap: wrap; gap: 6px; max-height: 220px; overflow: auto; padding-top: 10px; }
.inspection-names code { background: var(--el-fill-color-light); border-radius: 4px; padding: 3px 7px; font-size: 11px; overflow-wrap: anywhere; }
@media(max-width:600px) { .inspection-connections { grid-template-columns: minmax(0, 1fr); } }
</style>
