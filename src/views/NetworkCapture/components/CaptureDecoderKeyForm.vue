<script setup lang="ts">
import { shallowRef } from 'vue'
import CapturePasswordKeyForm from './CapturePasswordKeyForm.vue'
import type { CaptureAesMode, CaptureByteFormat, CaptureDecoderKeyInput, CaptureDecoderKeyRef } from '../utils/bodyDecoder'
defineProps<{ available: boolean; busy: boolean; keys: CaptureDecoderKeyRef[] }>()
const emit = defineEmits<{ add: [input: CaptureDecoderKeyInput]; remove: [id: string] }>()
const keySource=shallowRef<'raw'|'pbkdf2'>('raw')
const value = shallowRef(''), format = shallowRef<CaptureByteFormat>('hex'), mode = shallowRef<CaptureAesMode>('AES-GCM')
function add() {
 const input = { value: value.value, format: format.value, mode: mode.value }
 value.value = ''; emit('add', input)
}
</script>
<template>
 <section class="decoder-key-form" aria-label="浏览器临时AES密钥">
  <p class="key-note">密钥仅在本窗口Worker内转换为不可导出的解密密钥，5分钟失效，最多4个。关闭、切换流量或请求/响应、重新读取正文会清除；不上传、不写缓存/数据库/规则或归档。不承诺浏览器内存中的字符串可被可靠擦除。</p>
  <el-alert v-if="!available" type="info" :closable="false" title="当前入口没有可用Web Crypto：AES需浏览器安全上下文（通常为HTTPS）。不明文上传密钥作为降级；其他解码仍可用。" />
  <div v-else>
   <el-radio-group v-model="keySource" :disabled="busy" aria-label="密钥来源"><el-radio-button value="raw">原始密钥</el-radio-button><el-radio-button value="pbkdf2">PBKDF2密码派生</el-radio-button></el-radio-group>
   <div class="key-grid"><el-form-item label="密钥算法"><el-select v-model="mode" aria-label="密钥算法" :disabled="busy"><el-option label="AES-GCM" value="AES-GCM" /><el-option label="AES-CBC / PKCS#7" value="AES-CBC" /><el-option label="AES-CTR（无认证）" value="AES-CTR" /></el-select></el-form-item><el-form-item v-if="keySource==='raw'" label="密钥编码"><el-select v-model="format" aria-label="密钥编码" :disabled="busy"><el-option label="Hex" value="hex" /><el-option label="标准Base64" value="base64" /></el-select></el-form-item></div>
   <CapturePasswordKeyForm v-if="keySource==='pbkdf2'" :mode="mode" :busy="busy" :full="keys.length>=4" @add="emit('add',$event)" />
   <el-form-item v-if="keySource==='raw'" label="临时密钥（16 / 24 / 32字节，不是密码）"><el-input v-model="value" type="password" maxlength="256" autocomplete="off" :disabled="busy" aria-label="临时AES密钥" /></el-form-item>
   <el-button v-if="keySource==='raw'" size="small" :disabled="busy || !value || keys.length>=4" @click="add">添加临时密钥引用</el-button>
  </div>
  <div class="key-references"><span v-for="item in keys" :key="item.id" class="key-reference"><span>{{ item.id }} · {{ item.mode }} · {{ item.bits }}位 · 到期 {{ new Date(item.expires).toLocaleTimeString() }}</span><el-button size="small" text :disabled="busy" :aria-label="'移除'+item.id" @click="emit('remove',item.id)">移除</el-button></span></div>
 </section>
</template>
<style scoped>
.decoder-key-form { padding:14px;border:1px solid var(--el-border-color-light);border-radius:10px;margin:12px 0;min-width:0; }
.key-note { font-size:12px;line-height:1.8;color:var(--el-text-color-secondary);overflow-wrap:anywhere;margin-top:0; }
.key-grid { display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:12px; }
.key-references { display:grid;gap:6px;margin-top:8px; }
.key-reference { display:flex;align-items:center;justify-content:space-between;gap:8px;font-size:12px;overflow-wrap:anywhere; }
@media(max-width:520px) { .key-grid { grid-template-columns:minmax(0,1fr);gap:0; } }
</style>
