<script setup lang="ts">
import { computed, onBeforeUnmount, shallowRef, watch } from 'vue'
import { ElMessageBox } from 'element-plus'
import { useCaptureImportPreview } from '../composables/useCaptureImportPreview'
import { validateImportedVariables } from '../utils/importPreview'
import CaptureHarImport from './CaptureHarImport.vue'
import type {CaptureRule} from '../debugTypes'
const visible = defineModel<boolean>({ required: true })
const props = defineProps<{ sessionID: string; editable?: boolean; busy?: boolean; currentVariables?: string; harImportReady?:boolean;scriptReady?:boolean }>()
const emit = defineEmits<{ apply: [variables: Record<string, string>]; imported:[id:string];rules:[rules:CaptureRule[]] }>()
const { result, file, loading, error, select, reset } = useCaptureImportPreview()
const page = shallowRef(1), showValues = shallowRef(false), confirming = shallowRef(false), applyError = shallowRef('')
let generation = 0
onBeforeUnmount(() => { generation++ })
watch([visible, () => props.sessionID, () => props.currentVariables, () => props.editable], () => { generation++; reset(); page.value = 1; showValues.value = false; applyError.value = '' }, { flush: 'sync' })
const rows = computed(() => result.value?.kind === 'har' ? result.value.rows.slice((page.value - 1) * 50, page.value * 50) : [])
const variables = computed(() => result.value?.kind === 'environment' ? Object.entries(result.value.variables).map(([key, value]) => ({ key, value })) : [])
function choose(event: Event) {
 const input = event.target as HTMLInputElement
 generation++; page.value = 1; showValues.value = false; applyError.value = ''; select(input.files?.[0]); input.value = ''
}
async function applyRules(){
 if(!props.editable || props.busy || !props.scriptReady || confirming.value || result.value?.kind!=='proxy-rules' || result.value.unsupported.length || !result.value.rules.length)return
 const expected=generation, rules=JSON.parse(JSON.stringify(result.value.rules)) as CaptureRule[]
 confirming.value=true
 try{
  await ElMessageBox.confirm('将用预览的ProxyPin转换规则替换当前未保存规则草稿，变量及弱网保留。只带入，不保存、不执行。继续？','带入规则草稿',{type:'warning',confirmButtonText:'替换草稿',cancelButtonText:'取消',autofocus:false})
  if(expected===generation && visible.value && props.editable && !props.busy){emit('rules',rules);visible.value=false}
 }catch{/* cancelled */}
 finally{confirming.value=false}
}
async function apply() {
 if (!props.editable || props.busy || confirming.value || result.value?.kind !== 'environment') return
 const expected = generation
 try {
  const current = validateImportedVariables(JSON.parse(props.currentVariables || '{}'))
  const imported = result.value.variables
  const merged = validateImportedVariables({ ...current, ...imported })
  const conflicts = Object.keys(imported).filter(key => Object.prototype.hasOwnProperty.call(current, key)).length
  confirming.value = true
  await ElMessageBox.confirm(`合并${Object.keys(imported).length}个变量，其中${conflicts}个同名变量将替换。仅带入草稿，不保存、不执行请求，确认？`, '带入变量草稿', { type: 'warning', confirmButtonText: '带入草稿', cancelButtonText: '取消', autofocus: false })
  if (expected !== generation || !visible.value || !props.editable || props.busy) return
  emit('apply', merged); visible.value = false
 } catch (cause) {
  if (cause instanceof Error && expected === generation) applyError.value = '无法带入：请先检查当前变量 JSON 和合并后的数量/大小。'
 } finally { confirming.value = false }
}
</script>
<template>
 <el-dialog v-model="visible" title="文件导入预览 · 仅本地解析" width="min(1000px,96vw)" append-to-body :close-on-click-modal="false" destroy-on-close>
  <div class="import-preview" aria-label="抓包文件本地预览" v-loading="loading">
   <p class="import-note">选择 HAR 1.2、环境变量或 ProxyPin 内嵌配置 JSON，最多8MiB。预览只在浏览器解析；只有明确确认“导入为独立历史会话”才上传HAR。解析最长3秒，切换会话或关闭取消预览。</p>
   <label class="import-picker">选择 JSON / HAR 文件<input type="file" accept=".json,.har,application/json" aria-label="选择导入预览文件" :disabled="confirming" @change="choose" /></label>
   <p v-if="loading" class="import-note" role="status">正在隔离解析…</p>
   <el-alert v-if="error || applyError" :title="error || applyError" type="error" :closable="false" />
   <template v-if="result">
    <p v-for="warning in result.warnings" :key="warning" class="import-note">{{ warning }}</p>
    <template v-if="result.kind==='har'">
     <p class="import-summary">HAR · 共{{ result.total }}条，支持预览{{ result.rows.length }}条，跳过{{ result.invalid }}条</p>
     <el-table :data="rows" max-height="360" empty-text="没有可预览的 HTTP 条目">
      <el-table-column prop="index" label="#" width="65" /><el-table-column prop="method" label="方法" width="95" />
      <el-table-column prop="url" label="URL（敏感参数已隐藏）" min-width="250" show-overflow-tooltip />
      <el-table-column prop="status" label="状态码" width="95" /><el-table-column prop="bodyBytes" label="响应字节" width="110" />
     </el-table>
     <el-pagination v-model:current-page="page" :page-size="50" :total="result.rows.length" layout="prev,pager,next" size="small" class="import-pages" />
     <CaptureHarImport v-if="file" :file="file" :valid="result.invalid===0 && result.total>0" :ready="!!harImportReady" @imported="emit('imported',$event);visible=false" />
    </template>
    <template v-else-if="result.kind==='proxy-rules'">
     <p class="import-summary">ProxyPin · 共{{result.total}}条，生成{{result.rules.length}}条，阻断项{{result.unsupported.length}}项</p>
     <el-alert v-if="result.unsupported.length" title="存在不支持项，禁止整批带入。请人工处理源文件后重试。" type="warning" :closable="false" />
     <p v-for="item in result.unsupported" :key="item" class="import-note">{{item}}</p>
     <el-table :data="result.rules" max-height="360"><el-table-column prop="phase" label="阶段" width="100" /><el-table-column prop="filter" label="转换后的过滤器" min-width="220" show-overflow-tooltip /><el-table-column label="JS代码" min-width="250"><template #default="{row}"><pre class="import-value">{{row.value}}</pre></template></el-table-column></el-table>
     <p v-if="!scriptReady" class="import-note">需容器交互会话与已就绪的JS沙箱才能带入。</p>
    </template>
    <template v-else>
     <div class="import-summary">环境变量 · {{ variables.length }}项 <el-checkbox v-model="showValues">显示变量值（可能敏感）</el-checkbox></div>
     <el-table :data="variables" max-height="360" empty-text="环境变量为空">
      <el-table-column prop="key" label="变量名" min-width="160" show-overflow-tooltip />
      <el-table-column label="将带入的值" min-width="220"><template #default="{row}"><pre class="import-value">{{ showValues ? row.value : '••••••' }}</pre></template></el-table-column>
     </el-table>
     <p v-if="!editable" class="import-note">如需带入，请在未启动的会话中打开“会话规则 → 导入预览”。运行会话不会热更新。</p>
    </template>
   </template>
  </div>
  <template #footer><el-button @click="visible=false">关闭</el-button><el-button v-if="editable && result?.kind==='proxy-rules'" type="primary" :disabled="busy || loading || !scriptReady || !!result.unsupported.length || !result.rules.length" :loading="confirming" @click="applyRules">替换规则草稿</el-button><el-button v-if="editable && result?.kind==='environment'" type="primary" :disabled="busy || loading" :loading="confirming" @click="apply">合并到变量草稿</el-button></template>
 </el-dialog>
</template>
<style scoped>
.import-preview { min-width:0; }
.import-note { color:var(--el-text-color-secondary);font-size:12px;line-height:1.8;overflow-wrap:anywhere; }
.import-picker { display:grid;gap:10px;padding:16px;margin:12px 0;border:1px dashed var(--el-border-color);border-radius:10px;color:var(--el-text-color-regular);font-size:13px;background:var(--el-fill-color-lighter); }
.import-picker input { max-width:100%;min-width:0;font:inherit; }
.import-summary { display:flex;align-items:center;flex-wrap:wrap;gap:12px;margin:14px 0;font-size:13px; }
.import-value { max-height:100px;overflow:auto;white-space:pre-wrap;overflow-wrap:anywhere;font-size:12px;line-height:1.7;margin:0; }
.import-pages { margin-top:14px;max-width:100%;overflow-x:auto; }
</style>
