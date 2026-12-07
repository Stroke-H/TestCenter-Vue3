<script setup lang="ts">
import { computed, shallowRef } from 'vue'
import { Connection, Lock } from '@element-plus/icons-vue'
import CaptureStatusPanel from './CaptureStatusPanel.vue'
import CaptureCapabilityTable from './CaptureCapabilityTable.vue'
import { captureBaseline, captureCapabilities, type CaptureCategory } from '../types'

const category = shallowRef<CaptureCategory>('all')
const categories: { value: CaptureCategory; label: string }[] = [
  { value: 'all', label: '全部能力' }, { value: 'capture', label: '采集与连接' },
  { value: 'debug', label: '调试与规则' }, { value: 'extend', label: '体验增强' }
]
const visibleCapabilities = computed(() => captureCapabilities.filter(item => category.value === 'all' || item.category === category.value))
</script>

<template>
  <main class="capture-page">
    <header class="capture-header">
      <div class="capture-title-group">
        <span class="capture-icon"><el-icon :size="22"><Connection /></el-icon></span>
        <div><div class="capture-title-row"><h1 class="capture-title">网络抓包</h1><el-tag size="small" effect="plain" type="info">接入准备中</el-tag></div><p class="capture-subtitle">保留 mitmproxy 原生能力，让连接、排查与验证更清晰。</p></div>
      </div>
      <span class="capture-boundary"><el-icon><Lock /></el-icon>独立模块 · 默认关闭</span>
    </header>

    <nav class="capture-filters" aria-label="能力分类">
      <button v-for="item in categories" :key="item.value" type="button" class="capture-filter" :class="{ 'is-active': category === item.value }" :aria-pressed="category === item.value" @click="category = item.value">{{ item.label }}</button>
    </nav>

    <div class="capture-layout">
      <CaptureStatusPanel v-bind="captureBaseline" />
      <div class="capture-main">
        <CaptureCapabilityTable :capabilities="visibleCapabilities" />
        <section class="capture-next" aria-labelledby="capture-next-title">
          <h2 id="capture-next-title" class="capture-next-title">从安全的第一条请求开始</h2>
          <p class="capture-next-description">下一步依次接通隔离运行时、私有存储、会话权限与本地合成测试。通过验证后再开放流量工作台，不使用示例数据冒充真实抓包。</p>
          <ol class="capture-steps"><li>部署并校验引擎</li><li>配置会话与权限</li><li>验证后主动启用</li></ol>
        </section>
      </div>
    </div>
  </main>
</template>

<style scoped>
.capture-page { min-width: 0; max-width: 1600px; margin: 0 auto; padding: 24px; color: var(--el-text-color-primary); }
.capture-header { display: flex; justify-content: space-between; align-items: center; gap: 18px; margin-bottom: 22px; }
.capture-title-group { display: flex; align-items: center; min-width: 0; gap: 13px; }
.capture-icon { display: grid; place-items: center; flex-shrink: 0; width: 44px; height: 44px; border-radius: 13px; background: var(--el-color-primary-light-9); color: var(--el-color-primary); }
.capture-title-row { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; }
.capture-title { margin: 0; font-size: 21px; font-weight: 600; letter-spacing: -.03em; }
.capture-subtitle { margin: 6px 0 0; font-size: 12px; line-height: 1.7; color: var(--el-text-color-secondary); overflow-wrap: anywhere; }
.capture-boundary { display: flex; gap: 6px; align-items: center; flex-shrink: 0; font-size: 12px; color: var(--el-text-color-secondary); }
.capture-filters { display: flex; flex-wrap: wrap; gap: 6px; margin-bottom: 16px; }
.capture-filter { padding: 8px 13px; background: transparent; border: 1px solid transparent; border-radius: 8px; font: inherit; font-size: 12px; color: var(--el-text-color-secondary); cursor: pointer; }
.capture-filter:hover { background: var(--el-fill-color-light); }
.capture-filter.is-active { background: var(--el-color-primary-light-9); color: var(--el-color-primary); border-color: var(--el-color-primary-light-8); }
.capture-filter:focus-visible { outline: 2px solid var(--el-color-primary); outline-offset: 2px; }
.capture-layout { display: grid; grid-template-columns: 292px minmax(0, 1fr); align-items: start; gap: 18px; }
.capture-main { display: grid; min-width: 0; gap: 16px; }
.capture-next { padding: 20px 22px; border: 1px dashed var(--el-border-color); border-radius: 14px; background: var(--el-bg-color); }
.capture-next-title { margin: 0; font-size: 14px; font-weight: 500; }
.capture-next-description { max-width: 800px; margin: 8px 0 16px; font-size: 12px; line-height: 1.8; color: var(--el-text-color-secondary); }
.capture-steps { display: flex; flex-wrap: wrap; gap: 12px 30px; padding-left: 18px; margin: 0; font-size: 12px; line-height: 1.8; color: var(--el-text-color-regular); }
@media (max-width: 1050px) { .capture-layout { grid-template-columns: minmax(0, 1fr); } }
@media (max-width: 600px) { .capture-page { padding: 16px 12px; } .capture-header { align-items: flex-start; flex-direction: column; gap: 12px; } .capture-title { font-size: 19px; } }
</style>
