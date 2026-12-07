<script setup lang="ts">
import { computed, shallowRef, useId, useTemplateRef, watch } from 'vue'
import { QuestionFilled } from '@element-plus/icons-vue'
import type { CaptureSession } from '@/api/networkCapture'
import { captureUsageSections } from '../usageGuide'

const props = defineProps<{ session?: CaptureSession; proxyHost?: string }>()
const visible = shallowRef(false)
const activeID = shallowRef('desktop')
const selected = computed(() => captureUsageSections.find(section => section.id === activeID.value) || captureUsageSections[0]!)
const contentID = useId()
const content = useTemplateRef<HTMLElement>('content')
const host = computed(() => props.session?.listen_host === '127.0.0.1' ? '本机回环地址（仅本机）' : props.proxyHost || '以本会话连接引导为准')
const device = computed(() => !props.session || props.session.listen_host === '127.0.0.1' ? '未指定手机，仅本机' : props.session.listen_host)
function open() { activeID.value = 'desktop'; visible.value = true }
watch(activeID, () => content.value?.scrollTo?.({ top: 0 }), { flush: 'post' })
</script>
<template>
 <el-button class="usage-trigger" type="primary" link size="small" aria-haspopup="dialog" :aria-expanded="visible" title="查看电脑与手机的完整抓包操作步骤" @click="open"><el-icon aria-hidden="true"><QuestionFilled /></el-icon><span>使用说明</span></el-button>
 <el-dialog v-if="visible" v-model="visible" title="网络抓包 · 使用说明" width="min(960px,94vw)" top="5vh" append-to-body destroy-on-close :close-on-click-modal="false" :style="{ maxHeight: '90vh', overflow: 'auto' }">
  <p class="usage-intro">电脑负责创建与查看，手机负责安装证书和配置代理。按章节操作，所有设置均由你手动确认。</p>
  <div v-if="session" class="usage-context" aria-label="当前会话连接信息"><span>代理主机：<strong>{{ host }}</strong></span><span>代理端口：<strong>{{ session.proxy_port || '启动后显示' }}</strong></span><span>目标设备：<strong>{{ device }}</strong></span></div>
  <div class="usage-layout">
   <nav class="usage-nav" aria-label="使用说明章节"><button v-for="section in captureUsageSections" :key="section.id" type="button" class="usage-section-button" :class="{ 'is-active': section.id === activeID }" :aria-pressed="section.id === activeID" :aria-controls="contentID" @click="activeID = section.id">{{ section.label }}</button></nav>
   <article :id="contentID" ref="content" class="usage-content" tabindex="0" :aria-labelledby="contentID + '-heading'">
    <h3 :id="contentID + '-heading'" class="usage-title" aria-live="polite">{{ selected.title }}</h3><p class="usage-lead">{{ selected.intro }}</p>
    <ol class="usage-steps"><li v-for="step in selected.steps" :key="step.title" class="usage-step"><h4 class="usage-step-title">{{ step.title }}</h4><p class="usage-step-body">{{ step.body }}</p></li></ol>
    <aside v-if="selected.note" class="usage-note">{{ selected.note }}</aside>
    <div v-if="selected.sources?.length" class="usage-sources"><span>官方参考：</span><a v-for="source in selected.sources" :key="source.url" :href="source.url" target="_blank" rel="noopener noreferrer">{{ source.label }}</a></div>
   </article>
  </div>
  <template #footer><span class="usage-footer-note">仅查看说明，不会改变当前采集状态</span><el-button type="primary" @click="visible = false">我知道了</el-button></template>
 </el-dialog>
</template>
<style scoped>
.usage-trigger{gap:5px;padding:3px 6px;font-size:12px;flex-shrink:0}.usage-trigger:focus-visible{outline:2px solid var(--el-color-primary);outline-offset:3px;border-radius:5px}
.usage-intro{margin:0 0 12px;color:var(--el-text-color-secondary);font-size:13px;line-height:1.8}.usage-context{display:flex;flex-wrap:wrap;gap:7px 18px;padding:10px 12px;margin-bottom:14px;border-radius:8px;background:var(--el-fill-color-light);font-size:12px;line-height:1.7;overflow-wrap:anywhere}.usage-context strong{font-weight:500;color:var(--el-text-color-primary)}
.usage-layout{display:grid;grid-template-columns:150px minmax(0,1fr);gap:20px;height:min(54vh,560px);min-height:0;min-width:0}.usage-nav{display:flex;flex-direction:column;gap:6px;overflow:auto;min-width:0;min-height:0;padding:2px}.usage-section-button{border:0;border-radius:8px;background:transparent;padding:10px 12px;color:var(--el-text-color-regular);font:inherit;font-size:12px;text-align:left;cursor:pointer;line-height:1.5}.usage-section-button:hover{background:var(--el-fill-color-light)}.usage-section-button.is-active{color:var(--el-color-primary);background:var(--el-color-primary-light-9)}.usage-section-button:focus-visible{outline:2px solid var(--el-color-primary);outline-offset:-2px}
.usage-content{min-width:0;min-height:0;overflow:auto;overscroll-behavior:contain;padding:2px 10px 8px 2px;overflow-wrap:anywhere;scrollbar-gutter:stable}.usage-content:focus-visible{outline:2px solid var(--el-color-primary);outline-offset:-2px}.usage-title{margin:0 0 10px;font-size:17px;color:var(--el-text-color-primary);line-height:1.6}.usage-lead{margin:0 0 18px;font-size:13px;line-height:1.9;color:var(--el-text-color-secondary)}.usage-steps{margin:0;padding-left:25px}.usage-step{padding-left:4px;margin-bottom:18px;color:var(--el-color-primary);font-size:13px}.usage-step-title{margin:0 0 5px;font-size:13px;font-weight:600;line-height:1.8;color:var(--el-text-color-primary)}.usage-step-body{margin:0;font-size:13px;line-height:1.95;color:var(--el-text-color-regular)}.usage-note{padding:12px 14px;border-radius:8px;background:var(--el-color-primary-light-9);color:var(--el-text-color-regular);font-size:12px;line-height:1.9;white-space:normal}.usage-sources{display:flex;flex-wrap:wrap;gap:8px 14px;margin-top:16px;font-size:12px;line-height:1.8;color:var(--el-text-color-secondary)}.usage-sources a{color:var(--el-color-primary);text-decoration:underline}.usage-footer-note{margin-right:14px;font-size:12px;color:var(--el-text-color-secondary)}
@media(max-width:600px){.usage-layout{grid-template-columns:minmax(0,1fr);grid-template-rows:auto minmax(0,1fr);gap:12px;height:54vh}.usage-nav{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:5px;overflow:visible}.usage-section-button{padding:8px 5px;text-align:center;font-size:11px}.usage-content{padding-right:4px}.usage-title{font-size:15px}.usage-context{font-size:11px}.usage-footer-note{display:block;margin:0 0 10px;text-align:left}}
</style>
