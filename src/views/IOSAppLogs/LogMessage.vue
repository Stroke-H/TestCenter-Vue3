<script setup lang="ts">
import { computed, ref } from 'vue'
import { ArrowRight } from '@element-plus/icons-vue'
import { splitLogMessage } from './logMessageParts'
import LogSearchText from './LogSearchText.vue'

const props = defineProps<{ text: string; keyword?: string }>()
const emit = defineEmits<{ expand: [] }>()
const parts = computed(() => splitLogMessage(props.text))
const expanded = ref<Set<number>>(new Set())
const matchingObjects = computed(() => {
  const query = props.keyword?.trim().toLowerCase()
  return new Set(parts.value.flatMap((part, index) => query && part.type === 'object' && part.content.toLowerCase().includes(query) ? [index] : []))
})
function toggle(index: number) {
  if (expanded.value.has(index)) expanded.value.delete(index)
  else { expanded.value.add(index); emit('expand') }
}
</script>

<template>
  <span class="ios-log-message"><template v-for="(part, index) in parts" :key="index"><LogSearchText v-if="part.type === 'text'" :text="part.text" :keyword="keyword" /><span v-else class="ios-log-object" :class="{ 'is-expanded': expanded.has(index), 'has-match': matchingObjects.has(index) }"><button
    type="button" class="ios-log-object__toggle" :aria-expanded="expanded.has(index)"
    :aria-label="expanded.has(index) ? '收起对象内容' : '展开对象内容'"
    :title="expanded.has(index) ? '收起大括号内的内容' : `展开大括号内的内容（${part.lines} 行）`"
    @click.stop="toggle(index)"
  ><el-icon><ArrowRight /></el-icon><span>{{ expanded.has(index) ? '{' : '{ … }' }}</span><span class="ios-log-object__hint">{{ expanded.has(index) ? '收起' : `${part.lines} 行 · 展开` }}</span><span v-if="matchingObjects.has(index)" class="ios-log-object__match-hint">含匹配词</span></button><template v-if="expanded.has(index)"><span class="ios-log-object__content"><LogSearchText :text="part.content" :keyword="keyword" /></span><span class="ios-log-object__close">}</span></template></span></template></span>
</template>

<style scoped>
.ios-log-message { display: block; min-width: 0; white-space: pre-wrap; overflow-wrap: anywhere; font: inherit; }
.ios-log-object { white-space: pre-wrap; }
.ios-log-object__toggle { display: inline-flex; align-items: center; gap: 6px; max-width: 100%; margin: 0 2px; padding: 1px 7px; border: 1px solid #60a5fa35; border-radius: 6px; background: #1e3a5f66; color: #93c5fd; font: inherit; line-height: 1.5; vertical-align: baseline; cursor: pointer; }
.ios-log-object__toggle:hover { background: #1d4ed833; border-color: #60a5fa80; }
.ios-log-object__toggle:focus-visible { outline: 2px solid #60a5fa; outline-offset: 2px; }
.ios-log-object__toggle .el-icon { flex-shrink: 0; font-size: 10px; transition: transform .15s ease; }
.is-expanded > .ios-log-object__toggle .el-icon { transform: rotate(90deg); }
.ios-log-object__hint { color: #94a3b8; font-size: 10px; }
.has-match > .ios-log-object__toggle { border-color: #fbbf2480; }
.ios-log-object__match-hint { color: #fde68a; font-size: 10px; }
.ios-log-object__content { color: #cbd5e1; }
.ios-log-object__close { color: #93c5fd; }
</style>
