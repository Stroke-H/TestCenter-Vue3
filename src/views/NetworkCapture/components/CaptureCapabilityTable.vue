<script setup lang="ts">
import type { CaptureCapability } from '../types'
defineProps<{ capabilities: readonly CaptureCapability[] }>()
</script>

<template>
  <section class="capture-capabilities" aria-labelledby="capture-capabilities-title">
    <header class="capture-table-heading">
      <div><h2 id="capture-capabilities-title" class="capture-table-title">能力接入清单</h2><p class="capture-table-description">原生能力与平台接入状态分开记录，未经验证不标记为可用。</p></div>
      <span class="capture-count">{{ capabilities.length }} 项</span>
    </header>
    <div class="capture-table-scroll" tabindex="0" role="region" aria-label="能力清单，可横向滚动">
      <table class="capture-table">
        <thead><tr><th scope="col">功能</th><th scope="col">引擎侧</th><th scope="col">平台侧</th><th scope="col">边界与说明</th></tr></thead>
        <tbody>
          <tr v-for="capability in capabilities" :key="capability.id">
            <th scope="row">{{ capability.title }}</th>
            <td><span class="capture-native-label">{{ capability.native }}</span></td>
            <td><span class="capture-pending">{{ capability.platform }}</span></td>
            <td class="capture-limit">{{ capability.limitation }}</td>
          </tr>
          <tr v-if="!capabilities.length"><td colspan="4" class="capture-empty">当前分类暂无能力条目。</td></tr>
        </tbody>
      </table>
    </div>
  </section>
</template>

<style scoped>
.capture-capabilities { min-width: 0; overflow: hidden; border: 1px solid var(--el-border-color-light); border-radius: 16px; background: var(--el-bg-color); }
.capture-table-heading { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; padding: 20px 22px; }
.capture-table-title { margin: 0; font-size: 15px; color: var(--el-text-color-primary); }
.capture-table-description { margin: 7px 0 0; font-size: 12px; line-height: 1.7; color: var(--el-text-color-secondary); }
.capture-count { flex-shrink: 0; font-size: 12px; color: var(--el-text-color-secondary); padding-top: 2px; }
.capture-table-scroll { overflow-x: auto; }
.capture-table-scroll:focus-visible { outline: 2px solid var(--el-color-primary); outline-offset: -2px; }
.capture-table { width: 100%; min-width: 620px; border-collapse: collapse; text-align: left; font-size: 12px; }
.capture-table thead { background: var(--el-fill-color-lighter); color: var(--el-text-color-secondary); }
.capture-table th, .capture-table td { padding: 15px 18px; border-top: 1px solid var(--el-border-color-extra-light); line-height: 1.7; vertical-align: top; }
.capture-table th { font-weight: 500; }
.capture-table tbody th { width: 150px; color: var(--el-text-color-primary); }
.capture-table td:nth-child(2) { width: 150px; }
.capture-table td:nth-child(3) { width: 90px; white-space: nowrap; }
.capture-native-label { color: var(--el-text-color-regular); }
.capture-pending { display: inline-block; padding: 1px 7px; border-radius: 5px; background: var(--el-fill-color); color: var(--el-text-color-secondary); }
.capture-limit { color: var(--el-text-color-secondary); overflow-wrap: anywhere; }
.capture-empty { text-align: center; color: var(--el-text-color-secondary); }
</style>
