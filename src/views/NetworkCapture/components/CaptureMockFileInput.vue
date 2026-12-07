<script setup lang="ts">
import { watch } from 'vue'
import type { CaptureRuleAsset } from '../debugTypes'
import { useCaptureMockAsset } from '../composables/useCaptureMockAsset'
const props=defineProps<{ sessionID:string; asset?:CaptureRuleAsset }>()
const emit=defineEmits<{ change:[asset:CaptureRuleAsset]; loading:[value:boolean] }>()
const {loading,error,upload}=useCaptureMockAsset(()=>props.sessionID,asset=>emit('change',asset))
watch(loading,value=>emit('loading',value),{immediate:true})
function select(event:Event){const input=event.target as HTMLInputElement,file=input.files?.[0];if(file)void upload(file);input.value=''}
</script>
<template>
 <section class="mock-file-input">
  <input type="file" :disabled="loading" aria-label="选择 Mock 文件" @change="select" />
  <p class="mock-file-note">单文件最多1 MiB，会话资源累计8 MiB；只保存到本人私有目录，不执行文件，不允许输入服务器路径。替换文件不会删除历史版本所引用的资源。</p>
  <p v-if="loading" role="status" class="mock-file-note">正在保存并校验文件…</p>
  <template v-if="asset"><p class="mock-file-name">{{ asset.name }} · {{ asset.size }} bytes</p><el-input :model-value="asset.mime" aria-label="文件响应 Content-Type" @update:model-value="emit('change',{...asset,mime:$event})" /><p class="mock-file-note">SHA-256：{{ asset.sha256 }}</p></template>
  <el-alert v-if="error" :title="error" type="error" :closable="false" />
 </section>
</template>
<style scoped>
.mock-file-input { min-width:0;border:1px solid var(--el-border-color-light);border-radius:10px;padding:12px;margin:12px 0; }
.mock-file-input input { width:100%;max-width:100%;font:inherit;font-size:12px; }
.mock-file-note { font-size:12px;line-height:1.8;color:var(--el-text-color-secondary);overflow-wrap:anywhere; }
.mock-file-name { font-size:13px;overflow-wrap:anywhere; }
</style>
