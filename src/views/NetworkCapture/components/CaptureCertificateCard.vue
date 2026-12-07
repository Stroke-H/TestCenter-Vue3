<script setup lang="ts">
import { computed } from 'vue'
import type { CaptureCertificateInfo } from '@/api/networkCapture'
const props = defineProps<{ certificate: CaptureCertificateInfo; deviceIP: string }>()
const expires = computed(() => {
 const date = new Date(props.certificate.not_after)
 return Number.isNaN(date.getTime()) ? '无法确认，请勿安装' : new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false }).format(date)
})
const fingerprint = computed(() => props.certificate.sha256.match(/.{1,2}/g)?.join(':') || '无法确认')
</script>
<template>
 <div class="certificate-card">
  <img :src="certificate.qr" alt="扫码直接下载本会话公开CA证书，无需登录" width="144" height="144" class="certificate-qr" />
  <div class="certificate-copy">
   <div class="certificate-heading"><strong>扫码下载抓包证书</strong><el-tag size="small" type="success" effect="plain">仅公开证书</el-tag></div>
   <p class="certificate-note">先关闭手机 Wi-Fi 代理，再用 IP 为 {{ deviceIP }} 的手机扫码（iOS 推荐自带相机/Safari），下载后手动安装并完全信任。无需登录平台，不包含私钥。</p>
   <dl class="certificate-meta"><div><dt>证书名称</dt><dd>{{ certificate.subject || '未提供名称' }}</dd></div><div><dt>有效至</dt><dd>{{ expires }}（北京时间）</dd></div><div><dt>SHA-256</dt><dd class="certificate-hash">{{ fingerprint }}</dd></div></dl>
   <a class="certificate-link" :href="certificate.url" target="_blank" rel="noopener noreferrer">{{ certificate.url }}</a>
   <p class="certificate-note certificate-tip">二维码下载入口仅在本会话采集中有效。证书按账号复用，不随停止采集而过期；不再使用时请手动移除。</p>
  </div>
 </div>
</template>
<style scoped>
.certificate-card{display:grid;grid-template-columns:144px minmax(0,1fr);align-items:start;gap:18px;min-width:0;padding:16px;border:1px solid var(--el-border-color-light);border-radius:12px;background:var(--el-bg-color)}
.certificate-qr{display:block;max-width:100%;height:auto;background:#fff;border-radius:8px}
.certificate-copy{min-width:0}.certificate-heading{display:flex;align-items:center;flex-wrap:wrap;gap:10px;color:var(--el-text-color-primary);font-size:14px}.certificate-note{font-size:12px;line-height:1.8;color:var(--el-text-color-secondary);margin:8px 0;overflow-wrap:anywhere}
.certificate-meta{margin:10px 0;font-size:12px}.certificate-meta>div{display:grid;grid-template-columns:64px minmax(0,1fr);gap:10px;margin-top:6px}.certificate-meta dt{color:var(--el-text-color-secondary)}.certificate-meta dd{margin:0;color:var(--el-text-color-primary);overflow-wrap:anywhere}.certificate-hash{font-family:var(--el-font-family-mono,monospace);font-size:11px;line-height:1.7}
.certificate-link{display:block;color:var(--el-color-primary);font-size:12px;line-height:1.7;overflow-wrap:anywhere}.certificate-tip{margin-bottom:0}
@media(max-width:600px){.certificate-card{grid-template-columns:minmax(0,1fr);padding:12px;gap:12px}.certificate-qr{margin:0 auto}}
</style>
