<script setup lang="ts">
import { computed, shallowRef, watch, onBeforeUnmount } from 'vue'
import { ElMessageBox } from 'element-plus'
import type { CaptureRuleDocument } from '../debugTypes'
import { useCaptureRuleHistory } from '../composables/useCaptureRuleHistory'
import { compareRuleDocuments } from '../utils/ruleHistory'
const visible = defineModel<boolean>({ required:true })
const props = defineProps<{ sessionID: string; current: CaptureRuleDocument; readonly: boolean; busy: boolean }>()
const emit = defineEmits<{ apply:[document:CaptureRuleDocument] }>()
const { items, selected, document, loading, detailLoading, error, select, load } = useCaptureRuleHistory(()=>props.sessionID,()=>visible.value,()=>props.current.revision)
const confirming = shallowRef(false)
const differences = computed(()=>document.value ? compareRuleDocuments(props.current,document.value) : [])
const preview = computed(()=>document.value ? JSON.stringify(document.value,null,2) : '')
let generation=0
watch([()=>props.sessionID,()=>props.current.revision,visible],()=>{generation++},{flush:'sync'})
onBeforeUnmount(()=>{generation++})
async function apply() {
 if (!document.value || props.readonly || props.busy || confirming.value) return
 const expected=generation, payload=JSON.parse(JSON.stringify(document.value)) as CaptureRuleDocument
 confirming.value=true
 try {
  await ElMessageBox.confirm('将此历史版本带入配置草稿，替换尚未保存的编辑。不会立即保存或改变运行会话，确认？','带入历史配置',{type:'warning',confirmButtonText:'带入草稿',cancelButtonText:'取消',autofocus:false})
  if (expected!==generation || !visible.value || props.readonly || props.busy) return
  emit('apply',payload);visible.value=false
 } catch { /* retain current draft */ }
 finally { confirming.value=false }
}
</script>
<template>
 <el-dialog v-model="visible" title="配置版本历史" width="min(980px,96vw)" append-to-body :close-on-click-modal="false">
  <div class="history-toolbar">
   <el-select :model-value="selected" :loading="loading" placeholder="选择历史版本" aria-label="历史配置版本" @change="select">
    <el-option v-for="item in items" :key="item.revision" :value="item.revision" :label="'版本 '+item.revision+' · '+item.rule_count+'条规则 · '+item.variable_count+'个变量'" />
   </el-select><el-button :disabled="loading || confirming" @click="load">刷新历史</el-button>
  </div>
  <p class="history-note">对比当前已保存版本 {{ current.revision }} 与历史版本。时间为数据库记录时间；只读取本人会话，变量值可能敏感，请勿随意分享。</p>
  <el-alert v-if="error" :title="error" type="error" :closable="false" />
  <el-empty v-if="!loading && !error && !items.length" :image-size="60" description="尚无已保存配置版本" />
  <section v-if="document" v-loading="detailLoading" class="history-content">
   <p class="history-note">版本 {{ document.revision }} · {{ items.find(item=>item.revision===selected)?.created_at }} · {{ differences.length }} 项差异，最多展示前200项</p>
   <el-table :data="differences.slice(0,200)" max-height="300" empty-text="与当前已保存配置一致">
    <el-table-column prop="field" label="配置项" min-width="170" show-overflow-tooltip />
    <el-table-column label="当前已保存" min-width="220"><template #default="{row}"><pre class="history-value">{{ row.before }}</pre></template></el-table-column>
    <el-table-column label="历史版本" min-width="220"><template #default="{row}"><pre class="history-value history-changed">{{ row.after }}</pre></template></el-table-column>
   </el-table>
   <details class="history-raw"><summary>查看该版本完整配置</summary><pre class="history-json">{{ preview }}</pre></details>
  </section>
  <el-alert v-if="readonly" title="运行或历史会话只读。如需使用旧配置，请先复制为新会话，再在新草稿里编辑。" type="info" :closable="false" />
  <template #footer><el-button @click="visible=false">关闭</el-button><el-button v-if="!readonly" type="primary" :disabled="!document || loading || detailLoading || busy" :loading="confirming" @click="apply">带入配置草稿</el-button></template>
 </el-dialog>
</template>
<style scoped>
.history-toolbar { display:flex;gap:10px;align-items:center; }
.history-toolbar .el-select { flex:1;min-width:0; }
.history-note { color:var(--el-text-color-secondary);font-size:12px;line-height:1.8;overflow-wrap:anywhere; }
.history-content { min-width:0; }
.history-value { margin:0;max-height:100px;overflow:auto;white-space:pre-wrap;overflow-wrap:anywhere;font-size:12px;line-height:1.7;padding:8px;border-radius:6px; }
.history-changed { background:var(--el-color-warning-light-9); }
.history-raw { margin:16px 0;color:var(--el-text-color-regular);font-size:12px; }
.history-raw summary { cursor:pointer; }
.history-json { max-height:260px;overflow:auto;white-space:pre-wrap;overflow-wrap:anywhere;padding:12px;background:var(--el-fill-color-light);border-radius:8px; }
</style>
