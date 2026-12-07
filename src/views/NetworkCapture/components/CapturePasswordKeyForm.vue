<script setup lang="ts">
import { shallowRef } from 'vue'
import type {CaptureAesMode,CaptureDecoderKeyInput,CaptureByteFormat} from '../utils/bodyDecoder'
const props=defineProps<{mode:CaptureAesMode;busy:boolean;full:boolean}>()
const emit=defineEmits<{add:[value:CaptureDecoderKeyInput]}>()
const password=shallowRef(''),salt=shallowRef(''),format=shallowRef<CaptureByteFormat>('hex'),iterations=shallowRef(100000),bits=shallowRef<128|192|256>(256)
function add(){const value={value:password.value,format:format.value,mode:props.mode,derivation:{salt:salt.value,iterations:iterations.value,bits:bits.value}};password.value='';emit('add',value)}
</script>
<template>
 <div class="password-key">
  <p class="password-note">仅显式PBKDF2-HMAC-SHA256。不猜测OpenSSL/CryptoJS格式，不自动解开Salted__。密码、Salt只在本地Worker使用，不上传；参数需与实际协议一致。</p>
  <el-form-item label="临时派生密码"><el-input v-model="password" type="password" maxlength="1024" autocomplete="off" :disabled="busy" aria-label="临时派生密码" /></el-form-item>
  <div class="password-grid"><el-form-item label="Salt编码"><el-select v-model="format" :disabled="busy" aria-label="Salt编码"><el-option label="Hex" value="hex" /><el-option label="标准Base64" value="base64" /></el-select></el-form-item><el-form-item label="Salt（8～64字节）"><el-input v-model="salt" maxlength="256" :disabled="busy" aria-label="PBKDF2 Salt" /></el-form-item>
  <el-form-item label="迭代次数"><el-input-number v-model="iterations" :min="10000" :max="1000000" :precision="0" :disabled="busy" /></el-form-item><el-form-item label="派生密钥位数"><el-select v-model="bits" :disabled="busy" aria-label="派生密钥位数"><el-option v-for="value in [128,192,256]" :key="value" :label="String(value)" :value="value" /></el-select></el-form-item></div>
  <el-button size="small" :disabled="busy || full || !password || !salt" @click="add">派生临时密钥引用</el-button>
 </div>
</template>
<style scoped>
.password-note{font-size:12px;line-height:1.8;color:var(--el-text-color-secondary)}
.password-grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:0 12px}
@media(max-width:520px){.password-grid{grid-template-columns:minmax(0,1fr)}}
</style>
