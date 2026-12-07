<script setup lang="ts">
import { computed, shallowRef } from 'vue'
import type { CaptureDetail } from '@/api/networkCapture'
import { useCaptureBodyComparison } from '../composables/useCaptureBodyComparison'
const props=defineProps<{sessionID:string;before:CaptureDetail;after:CaptureDetail}>()
const side=shallowRef<'request'|'response'>('response')
const canRead=computed(()=>!!props.before[side.value==='request'?'request_body':'response_body']?.artifact_id && !!props.after[side.value==='request'?'request_body':'response_body']?.artifact_id)
const {comparison,loading,error,load}=useCaptureBodyComparison(()=>({sessionID:props.sessionID,before:props.before.id,after:props.after.id,side:side.value}))
</script>
<template>
 <section class="body-diff">
  <header class="body-diff-toolbar"><strong>正文内容差异</strong><el-radio-group v-model="side" size="small" aria-label="正文比较方向"><el-radio-button value="request">请求体</el-radio-button><el-radio-button value="response">响应体</el-radio-button></el-radio-group><el-button size="small" :disabled="!canRead" :loading="loading" @click="load">读取并比较正文</el-button></header>
  <p class="body-diff-note">仅点击后加载，每侧最多64 KiB；JSON使用字段路径，普通文本按行对齐，不执行内容。缺失/二进制/截断不能判为相同。</p>
  <el-alert v-if="error" :title="error" type="warning" :closable="false" />
  <template v-if="comparison">
   <p class="body-diff-note">{{ comparison.mode }} · {{ comparison.rawDifferent ? '原始文本不同；结构化视图可能忽略格式、键顺序或重复键' : '本次完整文本一致' }}<span v-if="comparison.limited"> · 已达比较边界，仅显示部分结果</span></p>
   <el-table :data="comparison.rows" max-height="300" empty-text="当前比较范围未发现结构化/行差异">
    <el-table-column prop="path" label="路径 / 行" min-width="170" show-overflow-tooltip />
    <el-table-column label="基准正文" min-width="230"><template #default="{row}"><pre class="body-diff-value">{{ row.before }}</pre></template></el-table-column>
    <el-table-column label="当前正文" min-width="230"><template #default="{row}"><pre class="body-diff-value changed">{{ row.after }}</pre></template></el-table-column>
   </el-table>
  </template>
 </section>
</template>
<style scoped>
.body-diff { margin-top:20px;padding-top:16px;border-top:1px solid var(--el-border-color-light);min-width:0; }
.body-diff-toolbar { display:flex;align-items:center;flex-wrap:wrap;gap:12px;font-size:13px; }
.body-diff-note { font-size:12px;line-height:1.8;color:var(--el-text-color-secondary);overflow-wrap:anywhere; }
.body-diff-value { margin:0;max-height:150px;overflow:auto;white-space:pre-wrap;overflow-wrap:anywhere;font-size:12px;line-height:1.7;padding:8px;border-radius:6px; }
.changed { background:var(--el-color-warning-light-9); }
</style>
