<script setup lang="ts">
import { reactive } from 'vue'

const visible = defineModel<boolean>({ required: true })
defineProps<{ busy: boolean }>()
const emit = defineEmits<{ create: [value: { name: string; device_ip: string; kind: string }] }>()

const input = reactive({ name: '', device_ip: '', kind: 'interactive' as 'interactive' | 'automated' })

const engineOptions = [
 {
  value: 'interactive' as const,
  title: '交互式 · mitmweb',
  badge: '推荐',
  summary: '提供同引擎原生 Web 专家视图，支持交互排查；若启用受控容器模式，额外支持 JS 脚本注入与弱网限速。适合日常手测及手机抓包。',
 },
 {
  value: 'automated' as const,
  title: '自动化 · mitmdump',
  badge: '轻量',
  summary: '纯后台无独立 Web 界面，启动更快、内存占用更低，支持 Header/Body 改写、Mock、延迟与断点规则。适合高并发与自动化测试。',
 },
]

function submit() {
 emit('create', {
  name: input.name.trim(),
  device_ip: input.device_ip.trim(),
  kind: input.kind,
 })
 input.name = ''
 visible.value = false
}
</script>

<template>
 <el-dialog v-model="visible" title="新建抓包会话" width="min(560px, 94vw)" destroy-on-close>
  <el-form label-position="top" @submit.prevent>
   <el-form-item label="会话名称（选填）">
    <el-input v-model="input.name" maxlength="60" clearable placeholder="留空将自动生成默认名称，例如：设备抓包 · 17:00" />
   </el-form-item>

   <el-form-item label="目标设备局域网 IP（可选）">
    <el-input v-model="input.device_ip" clearable placeholder="留空时只允许本机连接；手机抓包请填手机当前 Wi-Fi IP" />
    <p class="form-hint">填写后仅放行该设备与本机，不向其他局域网设备开放代理。</p>
   </el-form-item>

   <el-form-item label="原生引擎">
    <div class="engine-options" role="radiogroup" aria-label="选择原生抓包引擎">
     <button
      v-for="item in engineOptions"
      :key="item.value"
      type="button"
      class="engine-card"
      :class="{ 'is-active': input.kind === item.value }"
      role="radio"
      :aria-checked="input.kind === item.value"
      @click="input.kind = item.value"
     >
      <div class="engine-head">
       <strong>{{ item.title }}</strong>
       <el-tag size="small" :type="item.value === 'interactive' ? 'primary' : 'info'" effect="plain">{{ item.badge }}</el-tag>
      </div>
      <p class="engine-desc">{{ item.summary }}</p>
     </button>
    </div>
   </el-form-item>
  </el-form>

  <el-alert type="info" :closable="false" title="创建不会立即启动代理。每人最多运行一个会话；已停止的会话后续也可随时再启动或删除。" />
  <template #footer>
   <el-button @click="visible = false">取消</el-button>
   <el-button type="primary" :loading="busy" @click="submit">创建会话</el-button>
  </template>
 </el-dialog>
</template>

<style scoped>
.form-hint {
 font-size: 12px;
 line-height: 1.6;
 color: var(--el-text-color-secondary);
 margin: 6px 0 0;
}
.engine-options {
 display: grid;
 grid-template-columns: repeat(2, minmax(0, 1fr));
 gap: 10px;
 width: 100%;
}
.engine-card {
 display: flex;
 flex-direction: column;
 align-items: flex-start;
 gap: 6px;
 width: 100%;
 padding: 10px 12px;
 border: 1px solid var(--el-border-color-light);
 border-radius: 10px;
 background: var(--el-fill-color-lighter);
 color: var(--el-text-color-primary);
 text-align: left;
 font: inherit;
 cursor: pointer;
 transition: border-color 0.15s, background-color 0.15s;
}
.engine-card:hover {
 border-color: var(--el-color-primary-light-5);
}
.engine-card.is-active {
 border-color: var(--el-color-primary);
 background: var(--el-color-primary-light-9);
}
.engine-card:focus-visible {
 outline: 2px solid var(--el-color-primary);
 outline-offset: 1px;
}
.engine-head {
 display: flex;
 align-items: center;
 justify-content: space-between;
 gap: 6px;
 width: 100%;
 font-size: 13px;
}
.engine-desc {
 margin: 0;
 font-size: 11.5px;
 line-height: 1.55;
 color: var(--el-text-color-secondary);
}
@media (max-width: 560px) {
 .engine-options {
  grid-template-columns: minmax(0, 1fr);
 }
}
</style>
