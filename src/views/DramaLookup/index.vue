<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { Search } from '@element-plus/icons-vue'

interface DramaRecord {
  number: string
  id: string
  cn_title: string
  title: string
  lang: string
  online_status: string
  unlock_type: string
  groups: string[]
}

interface LookupResult {
  source: string
  matches: DramaRecord[]
}

const input = ref('')
const query = computed(() => input.value.trim())
const valid = computed(() => /^(?:[0-9]{1,24}|[a-fA-F0-9]{24})$/.test(query.value))
const result = ref<LookupResult | null>(null)
const errorMessage = ref('')
const loading = ref(false)
let pending: ReturnType<typeof setTimeout> | undefined
let active: AbortController | undefined

function cancelLookup() {
  clearTimeout(pending)
  pending = undefined
  active?.abort()
  active = undefined
  loading.value = false
}

async function lookup() {
  cancelLookup()
  if (!valid.value) return
  const controller = new AbortController()
  active = controller
  loading.value = true
  errorMessage.value = ''
  const base = String(import.meta.env.VITE_API_BASE_URL || '/api').replace(/\/$/, '')
  const timeout = setTimeout(() => controller.abort(), 12000)
  try {
    const response = await fetch(`${base}/drama-lookup?${new URLSearchParams({ id: query.value })}`, {
      credentials: 'include',
      signal: controller.signal,
      headers: { Accept: 'application/json' }
    })
    const data = await response.json()
    if (active !== controller) return
    if (!response.ok) throw new Error(data.error || '查询失败，请稍后重试')
    if (!Array.isArray(data.matches)) throw new Error('后端未返回查询结果，请确认已加载新版服务')
    result.value = data
  } catch (error) {
    if (active !== controller) return
    errorMessage.value = controller.signal.aborted
      ? '查询超时，请按回车重试'
      : error instanceof SyntaxError ? '暂时无法读取剧集清单，请确认已启动新版后端'
      : error instanceof Error ? error.message : '查询失败，请稍后重试'
  } finally {
    clearTimeout(timeout)
    if (active === controller) {
      active = undefined
      loading.value = false
    }
  }
}

watch(query, () => {
  cancelLookup()
  result.value = null
  errorMessage.value = ''
  if (valid.value) pending = setTimeout(lookup, 360)
}, { flush: 'sync' })
onBeforeUnmount(cancelLookup)
</script>

<template>
  <main class="lookup-page">
    <section class="search-panel">
      <header class="lookup-heading">
        <span class="heading-icon"><el-icon :size="22"><Search /></el-icon></span>
        <div>
          <h1>剧集查询</h1>
          <p>查询 BytePlus 媒资库清单中的分组和剧集详情。</p>
        </div>
      </header>
      <form @submit.prevent="lookup">
        <el-input
          v-model="input"
          :prefix-icon="Search"
          clearable
          size="large"
          aria-label="剧集编号或长 ID"
          autocomplete="off"
          spellcheck="false"
          placeholder="输入剧集编号或粘贴 24 位剧集 ID"
        />
      </form>
      <p v-if="query && !valid" class="lookup-hint is-invalid">请输入纯数字剧集编号，或完整的 24 位剧集 ID。</p>
      <p v-else class="lookup-hint">数字 ID 对应剧集编号，长 ID 对应剧集 ID。输入后自动查询。</p>
    </section>

    <section class="lookup-results" aria-live="polite" :aria-busy="loading">
      <p v-if="loading" class="lookup-hint">正在查询…</p>
      <el-alert v-else-if="errorMessage" :title="errorMessage" type="error" show-icon :closable="false" />
      <template v-else-if="result">
        <p class="result-caption"><strong>匹配 {{ result.matches.length }} 条</strong><span>数据源：{{ result.source }}</span></p>
        <div v-if="!result.matches.length" class="empty-state">本地 BytePlus 清单未收录该 ID，请核对编号。</div>
        <article v-for="(drama, index) in result.matches" :key="`${drama.id}-${index}`" class="result-card">
          <div class="result-heading">
            <div>
              <h2>{{ drama.cn_title || drama.title || '未填写剧名' }}</h2>
              <p v-if="drama.cn_title && drama.title">{{ drama.title }}</p>
            </div>
            <el-tag v-if="drama.online_status" :type="drama.online_status === '上线' ? 'success' : 'info'" effect="light">
              {{ drama.online_status }}
            </el-tag>
          </div>
          <section class="groups" aria-label="所属分组">
            <h3>所属分组</h3>
            <div class="group-list"><span v-for="group in drama.groups" :key="group" class="group-tag">{{ group }}</span></div>
          </section>
          <dl class="detail-grid">
            <div><dt>剧集编号</dt><dd class="identifier">{{ drama.number || '—' }}</dd></div>
            <div><dt>剧集 ID</dt><dd class="identifier">{{ drama.id }}</dd></div>
            <div><dt>语种</dt><dd>{{ drama.lang || '—' }}</dd></div>
            <div><dt>解锁类型</dt><dd>{{ drama.unlock_type || '—' }}</dd></div>
          </dl>
        </article>
      </template>
    </section>
  </main>
</template>

<style scoped>
.lookup-page { max-width: 1040px; margin: 0 auto; color: #172033; }
.search-panel, .result-card, .empty-state { border: 1px solid #e2e8f0; background: #fff; border-radius: 14px; padding: 20px; }
.search-panel { background: linear-gradient(125deg, #fff, #f6f7ff); }
.lookup-heading { display: flex; align-items: center; gap: 13px; margin-bottom: 16px; }
.heading-icon { display: grid; place-items: center; width: 42px; height: 42px; flex-shrink: 0; color: #4f46e5; background: #eceeff; border-radius: 12px; }
h1, h2, h3, p, dl, dd { margin: 0; }
h1 { font-size: 20px; }
.lookup-heading p, .lookup-hint, .result-caption, .result-heading p, dt { color: #64748b; font-size: 13px; }
.lookup-heading p, .result-heading p { margin-top: 4px; }
.lookup-hint { margin-top: 8px; }
.lookup-hint.is-invalid { color: #b45309; }
.lookup-results { display: grid; gap: 12px; margin-top: 14px; }
.result-caption, .result-heading, .group-list { display: flex; gap: 8px 16px; align-items: flex-start; flex-wrap: wrap; }
.result-heading { justify-content: space-between; }
.result-heading > div { min-width: 0; flex: 1 1 250px; overflow-wrap: anywhere; }
h2 { font-size: 17px; line-height: 1.45; }
.groups { background: #f7f8ff; border-radius: 10px; padding: 12px; margin: 15px 0; }
h3 { font-size: 13px; margin-bottom: 8px; }
.group-tag { color: #3730a3; background: #ebeaff; border: 1px solid #dbdafe; border-radius: 6px; font-size: 13px; padding: 4px 8px; overflow-wrap: anywhere; }
.detail-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
dd { margin-top: 3px; font-size: 14px; overflow-wrap: anywhere; }
.identifier { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
.empty-state { color: #64748b; text-align: center; font-size: 14px; }
@media (max-width: 600px) {
  .search-panel, .result-card { padding: 14px; }
  .detail-grid { grid-template-columns: minmax(0, 1fr); }
}
</style>
