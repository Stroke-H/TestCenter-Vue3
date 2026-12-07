<script setup lang="ts">
import type { CaptureDecodedBody } from '../utils/bodyDecoder'
defineProps<{ result?: CaptureDecodedBody }>()
</script>
<template>
 <section v-if="result" class="decoded-result" aria-label="仅展示的解码结果">
  <h3 class="result-title">解码结果 · {{ result.view === 'utf8' ? 'UTF-8' : 'Hex（二进制 / 非UTF-8）' }} · {{ result.bytes }} bytes</h3>
  <p v-if="result.warning" class="result-note">{{ result.warning }}</p>
  <el-alert v-if="result.limited" title="结果仅显示前64Ki字符，不是完整解码内容。原始流量与归档未改变。" type="warning" :closable="false" />
  <pre class="result-code" tabindex="0" aria-label="解码文本">{{ result.text || '（空内容）' }}</pre>
 </section>
</template>
<style scoped>
.decoded-result { min-width:0;border-top:1px solid var(--el-border-color-light);margin-top:18px;padding-top:10px; }
.result-title { font-size:13px;font-weight:500; }
.result-note { font-size:12px;line-height:1.8;color:var(--el-text-color-secondary);overflow-wrap:anywhere; }
.result-code { margin:12px 0;max-height:300px;overflow:auto;white-space:pre-wrap;overflow-wrap:anywhere;padding:14px;border-radius:8px;background:var(--el-fill-color-light);font-size:12px;line-height:1.7; }
</style>
