<script setup lang="ts">
import { computed } from 'vue'
import type { CaptureNetworkProfile } from '../debugTypes'
const model=defineModel<CaptureNetworkProfile|undefined>()
defineProps<{readonly:boolean;ready:boolean}>()
const profile=computed(()=>model.value || {enabled:false,delay_ms:0,jitter_ms:0,loss_percent:0,upload_kbps:0,download_kbps:0})
function update(key:keyof CaptureNetworkProfile,value:number|boolean|undefined){model.value={...profile.value,[key]:value??0}}
</script>
<template>
 <section class="network-profile">
  <header class="network-heading"><strong>会话弱网 · IPv4</strong><el-switch :model-value="profile.enabled" :disabled="readonly || !ready" aria-label="启用会话弱网" @update:model-value="update('enabled',!!$event)" /></header>
  <p class="network-note">仅影响本会话到上游的链路，不改电脑或办公网络。控制心跳、DNS、手机代理连接和原生视图不受模拟影响。双向各追加延迟与随机丢包；0带宽代表不限速。</p>
  <el-alert v-if="!ready" title="需容器交互会话及已就绪的专用VM；当前不可启用。" type="info" :closable="false" />
  <el-form v-if="profile.enabled" label-position="top" class="network-grid">
   <el-form-item label="单向延迟 ms"><el-input-number :model-value="profile.delay_ms" :min="0" :max="1000" :precision="0" :disabled="readonly" @update:model-value="update('delay_ms',$event)" /></el-form-item>
   <el-form-item label="抖动 ms"><el-input-number :model-value="profile.jitter_ms" :min="0" :max="profile.delay_ms" :precision="0" :disabled="readonly" @update:model-value="update('jitter_ms',$event)" /></el-form-item>
   <el-form-item label="每方向随机丢包 %"><el-input-number :model-value="profile.loss_percent" :min="0" :max="30" :precision="0" :disabled="readonly" @update:model-value="update('loss_percent',$event)" /></el-form-item>
   <el-form-item label="上行 Kbit/s（0不限速）"><el-input-number :model-value="profile.upload_kbps" :min="0" :max="100000" :precision="0" :disabled="readonly" @update:model-value="update('upload_kbps',$event)" /></el-form-item>
   <el-form-item label="下行 Kbit/s（0不限速）"><el-input-number :model-value="profile.download_kbps" :min="0" :max="100000" :precision="0" :disabled="readonly" @update:model-value="update('download_kbps',$event)" /></el-form-item>
  </el-form>
  <p v-if="profile.enabled" class="network-note">非零带宽最小64Kbit/s。启动时固定，失败将停止该会话；停止后其网络随会话回收，不热改现有会话。IPv6不在本轮模拟范围。</p>
 </section>
</template>
<style scoped>
.network-profile{display:grid;gap:8px;margin:18px 0;padding:14px;border:1px solid var(--el-border-color-light);border-radius:10px;background:var(--el-fill-color-lighter)}
.network-heading{display:flex;justify-content:space-between;align-items:center;gap:12px;font-size:13px}
.network-note{margin:0;color:var(--el-text-color-secondary);font-size:12px;line-height:1.8}
.network-grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:0 14px;margin-top:8px}
@media(max-width:520px){.network-grid{grid-template-columns:minmax(0,1fr)}}
</style>
