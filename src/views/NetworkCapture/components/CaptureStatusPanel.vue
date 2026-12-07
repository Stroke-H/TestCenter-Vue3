<script setup lang="ts">
defineProps<{
  engine: string
  targetVersion: string
  connected: boolean
  label: string
  description: string
}>()
</script>

<template>
  <aside class="capture-status" aria-labelledby="capture-status-title">
    <span class="capture-eyebrow">ENGINE BASELINE</span>
    <h2 id="capture-status-title" class="capture-panel-title">引擎与安全边界</h2>
    <div class="capture-engine"><strong>{{ engine }}</strong><code>{{ targetVersion }}</code></div>
    <el-tag :type="connected ? 'success' : 'info'" effect="light" round>{{ label }}</el-tag>
    <p class="capture-description">{{ description }}</p>
    <dl class="capture-facts">
      <div class="capture-fact"><dt>运行方式</dt><dd>按需启动 · 一会话一引擎</dd></div>
      <div class="capture-fact"><dt>原生界面</dt><dd>仅本机监听 · 保留鉴权</dd></div>
      <div class="capture-fact"><dt>系统网络</dt><dd>不自动修改代理与证书</dd></div>
      <div class="capture-fact"><dt>原始流量</dt><dd>私有存储 · 不进入 Git</dd></div>
    </dl>
    <div class="capture-notice">
      <strong>尚未启用流量采集</strong>
      <span>运行时、数据表与权限接通并通过验证后，才会开放创建会话。</span>
    </div>
  </aside>
</template>

<style scoped>
.capture-status { min-width: 0; padding: 22px; border: 1px solid var(--el-border-color-light); border-radius: 16px; background: var(--el-bg-color); }
.capture-eyebrow { color: var(--el-text-color-secondary); font-size: 10px; letter-spacing: .12em; font-weight: 600; }
.capture-panel-title { margin: 7px 0 20px; font-size: 15px; color: var(--el-text-color-primary); }
.capture-engine { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; margin-bottom: 12px; }
.capture-engine strong { font-size: 21px; letter-spacing: -.03em; }
.capture-engine code { padding: 3px 7px; border-radius: 5px; background: var(--el-fill-color-light); color: var(--el-text-color-secondary); font-size: 11px; }
.capture-description { margin: 14px 0 20px; font-size: 12px; line-height: 1.8; color: var(--el-text-color-secondary); overflow-wrap: anywhere; }
.capture-facts { margin: 0; }
.capture-fact { display: grid; grid-template-columns: 64px minmax(0, 1fr); gap: 8px; padding: 12px 0; border-top: 1px solid var(--el-border-color-extra-light); font-size: 12px; line-height: 1.6; }
.capture-fact dt { color: var(--el-text-color-secondary); }
.capture-fact dd { margin: 0; color: var(--el-text-color-regular); overflow-wrap: anywhere; }
.capture-notice { display: flex; flex-direction: column; gap: 6px; margin-top: 18px; padding: 13px; border-radius: 10px; background: var(--el-fill-color-light); font-size: 12px; line-height: 1.7; color: var(--el-text-color-secondary); }
.capture-notice strong { color: var(--el-text-color-regular); font-weight: 500; }
</style>
