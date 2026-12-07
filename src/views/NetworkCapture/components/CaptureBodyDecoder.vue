<script setup lang="ts">
import { computed, onMounted, shallowRef, watch } from 'vue'
import { useCaptureDecoder } from '../composables/useCaptureDecoder'
import type { CaptureByteFormat, CaptureCodec } from '../utils/bodyDecoder'
import CaptureDecoderKeyForm from './CaptureDecoderKeyForm.vue'
import CaptureDecodedResult from './CaptureDecodedResult.vue'
const visible = defineModel<boolean>({ required: true })
const props = defineProps<{ sessionID: string; flowID: string; side: 'request' | 'response' }>()
const { source, sourceEncoding, bodyLoaded, loading, busy, error, result, keys, loadBody, discardResult, decode, addKey, removeKey } = useCaptureDecoder(() => ({ sessionID: props.sessionID, flowID: props.flowID, side: props.side }))
const codec = shallowRef<CaptureCodec>('base64'), format = shallowRef<CaptureByteFormat>('base64'), parameterFormat = shallowRef<CaptureByteFormat>('hex')
const sourcePath=shallowRef(''),counterBits=shallowRef(64)
const keyRef = shallowRef(''), iv = shallowRef(''), aad = shallowRef('')
const cryptoAvailable = typeof window !== 'undefined' && window.isSecureContext && !!globalThis.crypto?.subtle
const selectedKey = computed(() => keys.value.find(item => item.id === keyRef.value))
const locked = computed(() => loading.value || busy.value)
watch([codec, format, parameterFormat, keyRef, iv, aad, source,sourcePath,counterBits], discardResult)
watch(keys, values => { if (!values.some(item => item.id === keyRef.value)) keyRef.value = values[0]?.id || '' })
watch(() => selectedKey.value?.mode, mode => { if (mode !== 'AES-GCM') aad.value = '' })
function run() { decode({ codec: codec.value, format: format.value, keyRef: keyRef.value, iv: iv.value, parameterFormat: parameterFormat.value, aad: aad.value,sourcePath:sourcePath.value,counterBits:counterBits.value }) }
onMounted(loadBody)
</script>
<template>
 <el-dialog v-model="visible" title="正文解码 · 仅本地展示" width="min(960px,96vw)" align-center append-to-body :close-on-click-modal="false">
  <div class="decoder-workspace" v-loading="loading" tabindex="0" role="region" aria-label="本地解码工作区">
   <p class="decoder-note">{{ side === 'request' ? '请求' : '响应' }}正文 · {{ sourceEncoding || '按需读取中' }}。只调用现有正文读取接口；解码和密钥在浏览器处理，不修改原始包，不自动解压、不执行内容。单次操作3秒，输入128KiB、字节解码64KiB；不支持截断正文。</p>
   <el-button size="small" :disabled="locked" @click="loadBody">重新读取正文并清除密钥</el-button>
   <el-form v-if="bodyLoaded" label-position="top" class="decoder-form" @submit.prevent>
    <el-form-item label="解码方式"><el-select v-model="codec" aria-label="解码方式" :disabled="locked"><el-option label="Base64 → 字节 / UTF-8" value="base64" /><el-option label="Hex → 字节 / UTF-8" value="hex" /><el-option label="URL百分号解码（保留+）" value="url" /><el-option label="JSON格式化" value="json" /><el-option label="AES手动解密" value="aes" /></el-select></el-form-item>
    <el-form-item label="本地输入副本（修改不影响原始正文）"><el-input v-model="source" type="textarea" :autosize="{minRows:3,maxRows:7}" maxlength="131072" :disabled="locked" aria-label="本地解码输入" /></el-form-item>
    <el-form-item label="JSON字段路径（可选，JSON Pointer，如 /data/ciphertext）"><el-input v-model="sourcePath" maxlength="256" :disabled="locked" aria-label="JSON字段路径" placeholder="留空使用全部输入；仅取字符串，不自动猜测字段" /></el-form-item>
    <template v-if="codec==='aes'">
     <CaptureDecoderKeyForm :available="cryptoAvailable" :busy="locked" :keys="keys" @add="addKey" @remove="removeKey" />
     <div class="decoder-grid"><el-form-item label="临时密钥引用"><el-select v-model="keyRef" aria-label="临时密钥引用" :disabled="locked || !cryptoAvailable" placeholder="先添加临时密钥"><el-option v-for="item in keys" :key="item.id" :value="item.id" :label="item.id+' · '+item.mode+' · '+item.bits+'位'" /></el-select></el-form-item><el-form-item label="密文编码"><el-select v-model="format" aria-label="密文编码" :disabled="locked"><el-option label="标准Base64" value="base64" /><el-option label="Hex" value="hex" /></el-select></el-form-item></div>
     <div class="decoder-grid"><el-form-item label="IV / Nonce及AAD编码"><el-select v-model="parameterFormat" aria-label="参数编码" :disabled="locked"><el-option label="Hex" value="hex" /><el-option label="标准Base64" value="base64" /></el-select></el-form-item><el-form-item label="IV / Nonce"><el-input v-model="iv" maxlength="128" :disabled="locked" aria-label="IV或Nonce" /></el-form-item></div>
     <el-form-item v-if="selectedKey?.mode==='AES-CTR'" label="CTR计数位（1～128，按实际协议）"><el-input-number v-model="counterBits" :min="1" :max="128" :precision="0" :disabled="locked" /></el-form-item>
     <el-form-item v-if="selectedKey?.mode==='AES-GCM'" label="AAD（可选，按上面的参数编码填写）"><el-input v-model="aad" maxlength="8192" :disabled="locked" aria-label="附加认证数据AAD" /></el-form-item>
     <p class="decoder-note">GCM：12字节Nonce、128位Tag，密文需为“ciphertext || tag”；CBC：16字节IV、PKCS#7填充且无完整性认证。CTR：16字节Counter，显式计数位且无认证。可用JSON Pointer取字符串及PBKDF2-SHA256派生；不自动解析Salted__封装、ECB或猜测加密参数。非UTF-8结果按Hex显示。</p>
    </template>
    <el-button type="primary" size="small" :loading="busy" :disabled="loading || (codec==='aes' && (!cryptoAvailable || !selectedKey))" @click="run">仅解码显示</el-button>
   </el-form>
   <el-alert v-if="error" :title="error" type="warning" :closable="false" class="decoder-error" />
   <CaptureDecodedResult :result="result" />
  </div>
  <template #footer><el-button @click="visible=false">关闭并清除临时数据</el-button></template>
 </el-dialog>
</template>
<style scoped>
.decoder-workspace { min-width:0;max-height:65vh;overflow:auto;overscroll-behavior:contain;padding-right:4px; }
.decoder-note { font-size:12px;color:var(--el-text-color-secondary);line-height:1.8;overflow-wrap:anywhere; }
.decoder-form { margin-top:16px; }
.decoder-grid { display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:12px; }
.decoder-error { margin-top:14px; }
@media(max-width:560px) { .decoder-grid { grid-template-columns:minmax(0,1fr);gap:0; } }
</style>
