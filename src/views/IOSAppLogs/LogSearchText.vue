<script setup lang="ts">
import { computed } from 'vue'
import { splitLogSearchMatches } from './logMessageParts'

const props = defineProps<{ text: string; keyword?: string }>()
const segments = computed(() => splitLogSearchMatches(props.text, props.keyword || ''))
</script>

<template>
  <template v-for="(segment, index) in segments" :key="index"><mark v-if="segment.matched" class="ios-log-search-match">{{ segment.text }}</mark><template v-else>{{ segment.text }}</template></template>
</template>

<style scoped>
.ios-log-search-match { padding: 0; border-radius: 2px; background: #fde68a; color: #422006; box-shadow: 0 0 0 1px #fbbf2433; font: inherit; }
</style>
