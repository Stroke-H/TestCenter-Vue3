<script setup lang="ts">
import { computed, onBeforeUnmount, shallowRef, watch } from 'vue'
import { captureApi, type CaptureMobileGuideInfo, type CaptureSession } from '@/api/networkCapture'
import CaptureCertificateCard from './CaptureCertificateCard.vue'
const props = defineProps<{ session: CaptureSession; ready?: boolean; host?: string }>()
const visible = shallowRef(false), loading = shallowRef(false), error = shallowRef('')
const guide = shallowRef<CaptureMobileGuideInfo>()
const mobileSession = computed(() => props.session.listen_host !== '127.0.0.1')
const running = computed(() => props.session.state === 'running' && mobileSession.value)
let controller: AbortController | undefined, generation = 0, disposed = false
function reset() { generation++; controller?.abort(); guide.value = undefined; error.value = ''; loading.value = false }
async function load() {
 reset()
 if (disposed || !running.value) return
 loading.value = true
 const expected = generation
 controller = new AbortController()
 try {
  const value = props.host
   ? await captureApi.mobileGuide(props.session.id, controller.signal, props.host)
   : await captureApi.mobileGuide(props.session.id, controller.signal)
  if (expected === generation && !disposed) {
   guide.value = value
   if (props.ready && !value.certificate) error.value = '后端未返回证书二维码，请刷新能力状态或确认后端已更新'
  }
 } catch (cause) { if (expected === generation && !disposed) error.value = cause instanceof Error ? cause.message : '连接引导不可用' }
 finally { if (expected === generation && !disposed) loading.value = false }
}
function open() { visible.value = true; if (!guide.value && !loading.value) void load() }
watch([() => props.session.id, () => props.session.state, () => props.session.listen_host, () => props.ready, () => props.host], () => {
 visible.value = false; reset()
 if (running.value && props.ready) void load()
}, { immediate: true, flush: 'sync' })
onBeforeUnmount(() => { disposed = true; reset() })
</script>
<template>
 <section class="mobile-certificate" aria-label="手机抓包证书与连接" :aria-busy="loading">
  <CaptureCertificateCard v-if="running && guide?.certificate" :certificate="guide.certificate" :device-i-p="session.listen_host" />
  <div v-else class="certificate-placeholder" role="status">
   <strong>手机证书二维码</strong>
   <span v-if="!mobileSession">本机会话不开放手机证书下载；新建时填写目标手机的局域网 IP 后可使用。</span>
   <span v-else-if="session.state === 'draft'">会话已创建。点击“开始抓包”后，将自动显示证书下载二维码，不会自动启动代理。</span>
   <span v-else-if="!running">{{ session.state === 'starting' ? '引擎启动中，证书就绪后会自动显示二维码。' : '会话未在采集，证书下载入口已关闭；之前安装的证书不会自动失效。' }}</span>
   <span v-else-if="!ready">后端尚未加载证书二维码功能；原有公开 CA 下载与连接引导仍可使用。</span>
   <span v-else-if="loading">正在读取证书并生成二维码…</span>
   <span v-else>证书信息暂不可用，请重试。</span>
  </div>
  <div v-if="error" class="certificate-error" role="alert">{{ error }}</div>
  <div v-if="running" class="mobile-actions">
   <el-button v-if="ready" size="small" :loading="loading" @click="load">{{ error ? '重试生成二维码' : '刷新证书二维码' }}</el-button>
   <el-button size="small" @click="open">查看手机连接步骤</el-button>
  </div>
 </section>
 <el-dialog v-if="visible" v-model="visible" title="手机连接与证书安装" width="min(680px,94vw)" append-to-body :close-on-click-modal="false">
  <section v-loading="loading" class="mobile-guide">
   <el-alert v-if="error" :title="error" type="warning" :closable="false" />
   <template v-if="guide">
    <template v-if="!guide.certificate"><img :src="guide.qr" alt="旧版平台连接页二维码，需要登录" width="180" height="180" class="legacy-qr" /><a class="mobile-url" :href="guide.url" target="_blank" rel="noopener noreferrer">{{ guide.url }}</a></template>
    <p class="mobile-note">{{ guide.instructions }}</p>
    <el-descriptions :column="1" border size="small"><el-descriptions-item label="代理主机">{{ guide.proxy_host }}</el-descriptions-item><el-descriptions-item label="代理端口">{{ guide.proxy_port }}</el-descriptions-item><el-descriptions-item label="允许的设备 IP">{{ guide.device_ip }}</el-descriptions-item></el-descriptions>
    <ol class="mobile-steps"><li v-if="guide.certificate">手机与电脑处于可互访的局域网。下载时先关闭手机 Wi-Fi 代理，扫描证书二维码并在 Safari 中下载，无需登录平台。</li><li v-else>旧版二维码打开平台连接页：请登录会话所属账号，再通过原有“下载公开 CA 证书”入口下载。后端更新后才支持直接下载二维码。</li><li>核对证书名称、到期日及 SHA-256。iOS：在“设置 → 已下载描述文件”（或“通用 → VPN与设备管理”）安装，然后在“通用 → 关于本机 → 证书信任设置”中仅启用这张证书。</li><li>Android：按系统版本手动安装用户 CA。App 不信任用户 CA 或有证书绑定时仍可能无法抓取，这里不会自动绕过。</li><li>完成证书安装后，在手机 Wi-Fi 代理设置中选择手动，填写上方主机和端口。只影响你手动配置的设备。</li><li>同一账号在 CA 未更换或过期时可复用，无需每次新建会话重装；更换账号或证书指纹变化时需重新核对。实际有效期以上方到期日为准，不是临时验收证书的24小时。</li><li>结束后停止会话并手动关闭设备代理；不再使用时移除对应抓包 CA。这里不会自动安装、信任证书或改变手机内容。</li></ol>
   </template>
  </section><template #footer><el-button @click="visible=false">关闭</el-button></template>
 </el-dialog>
</template>
<style scoped>
.mobile-certificate{width:100%;min-width:0;display:grid;gap:10px}.certificate-placeholder{display:grid;gap:7px;min-width:0;padding:14px 16px;border:1px dashed var(--el-border-color);border-radius:10px;background:var(--el-fill-color-lighter);font-size:12px;line-height:1.8;color:var(--el-text-color-secondary);overflow-wrap:anywhere}.certificate-placeholder strong{color:var(--el-text-color-primary);font-size:13px}.certificate-error{color:var(--el-color-danger);font-size:12px;line-height:1.7;overflow-wrap:anywhere}.mobile-actions{display:flex;gap:8px;flex-wrap:wrap;align-items:center}.mobile-actions :deep(.el-button+.el-button){margin-left:0}.nic-select{width:200px}
.mobile-guide{min-height:60px;min-width:0;max-height:70vh;overflow:auto;overscroll-behavior:contain}.legacy-qr{display:block;margin:0 auto 12px;background:#fff}.mobile-note,.mobile-steps{font-size:12px;line-height:1.9;color:var(--el-text-color-secondary)}.mobile-url{display:block;overflow-wrap:anywhere;color:var(--el-color-primary);font-size:12px;margin:10px 0}.mobile-steps{padding-left:20px}
</style>
