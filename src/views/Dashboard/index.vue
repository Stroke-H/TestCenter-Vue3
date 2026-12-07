<script setup lang="ts">
import { computed, ref, shallowRef, onMounted, onBeforeUnmount } from 'vue'
import * as Icons from '@element-plus/icons-vue'
import { useRouter } from 'vue-router'
import { usePermissionStore } from '@/stores'

const router = useRouter()
const permissionStore = usePermissionStore()

// ===== 数据结构定义 =====
interface ToolDef {
  id: string
  name: string
  description: string
  iconName: string
  iconColor: string
  iconBg: string
  path?: string
  action?: string
  statusIndicator?: 'toggle-off' | 'toggle-on' | 'dots' | 'ready' | 'on-hold'
  statusText?: string
  extra?: string
  permissionKey?: string
}

interface RecentTool {
  id: string
  name: string
  description: string
  iconName: string
  iconColor: string
  iconBg: string
  path?: string
  permissionKey?: string
  timestamp: number
}

// ===== 最近使用缓存逻辑 =====
const recentTools = ref<RecentTool[]>([])
const projectTreeDescription = '项目记录，快速查看测试时间与需求点'

const normalizeRecentTool = (tool: RecentTool): RecentTool => {
  if (tool.id === 'network-capture' || tool.path === '/network_capture') {
    return { ...tool, permissionKey: 'dashboard.network_capture.visible', path: '/network_capture' }
  }
  if (tool.id === 'push-test' || tool.name === '推送测试') {
    return {
      ...tool,
      id: 'push-test',
      path: '/push_test',
      permissionKey: 'dashboard.com_api_commit.visible'
    }
  }
  if (tool.id !== 'acceptance-project-tree' && tool.name !== '验收项目树') {
    return tool
  }

  return {
    ...tool,
    id: 'acceptance-project-tree',
    name: '项目树',
    description: projectTreeDescription,
    permissionKey: 'dashboard.project_tree.visible'
  }
}

const canAccessRecentTool = (tool: RecentTool) => {
  if (tool.id === 'network-capture' || tool.path === '/network_capture') {
    return permissionStore.canAccess('dashboard.network_capture.visible')
  }
  if (tool.id === 'acceptance-project-tree' || tool.path === '/test_process/project_tree') {
    return permissionStore.canAccess('dashboard.project_tree.visible')
  }
  return permissionStore.canAccess(tool.permissionKey)
}

const visibleRecentTools = computed(() => recentTools.value.filter(canAccessRecentTool))

onMounted(() => {
  const cached = localStorage.getItem('recent_tools_cache')
  if (cached) {
    try {
      recentTools.value = JSON.parse(cached).map(normalizeRecentTool).filter(canAccessRecentTool)
      localStorage.setItem('recent_tools_cache', JSON.stringify(recentTools.value))
    } catch (e) {}
  }
})

const addToRecent = (tool: ToolDef | RecentTool) => {
  const newTool: RecentTool = {
    id: tool.id,
    name: tool.name,
    description: tool.description,
    iconName: tool.iconName,
    iconColor: tool.iconColor,
    iconBg: tool.iconBg,
    path: tool.path,
    permissionKey: tool.permissionKey,
    timestamp: Date.now()
  }

  // 过滤掉同名记录并插入到队首
  let list = recentTools.value.filter(t => t.name !== newTool.name)
  list.unshift(newTool)
  
  // 限制最多四个卡片
  if (list.length > 4) {
    list = list.slice(0, 4)
  }
  
  recentTools.value = list
  localStorage.setItem('recent_tools_cache', JSON.stringify(list))
}

const clearHistory = () => {
  recentTools.value = []
  localStorage.removeItem('recent_tools_cache')
}

// 通用跳转与记录逻辑
const handleLaunch = (tool: ToolDef | RecentTool) => {
  addToRecent(tool)
  if (tool.path) {
    router.push(tool.path)
    return
  }
  router.push({
    path: '/com_api_commit',
    query: {
      name: tool.name,
      desc: tool.description
    }
  })
}

const handleRouteLaunch = (path: string, tool: ToolDef) => {
  handleLaunch({ ...tool, path })
}

// ===== 静态卡片数据列表 =====

// 原 Recently Used 移至 API Tools
const apiTools = ref<ToolDef[]>([
  {
    id: 'episode-playback-test',
    name: '剧集播放接口测试',
    description: '结合 K6 压测引擎的流媒体播放链路性能测试',
    iconName: 'VideoPlay',
    iconColor: '#10b981',
    iconBg: 'rgba(16, 185, 129, 0.1)',
    statusIndicator: 'ready'
  },
  {
    id: 'external-subtitle-test',
    name: '剧集外挂字幕测试',
    description: '全量检查外挂剧字幕数量、语种、时间轴和字幕文件可用性',
    iconName: 'DocumentChecked',
    iconColor: '#0ea5e9',
    iconBg: 'rgba(14, 165, 233, 0.12)',
    statusIndicator: 'ready'
  },
  {
    id: 'short-drama-api-test',
    name: '短剧类接口测试',
    description: '聚合短剧项目的登录、剧集、章节与播放链路接口测试',
    iconName: 'VideoCamera',
    iconColor: '#0ea5e9',
    iconBg: 'rgba(14, 165, 233, 0.12)',
    statusIndicator: 'on-hold'
  },
  {
    id: 'delete-account',
    name: '删除账号',
    description: '删除指定账号数据',
    iconName: 'Delete',
    iconColor: '#ef4444',
    iconBg: 'rgba(239, 68, 68, 0.1)',
    statusIndicator: 'ready'
  },
  {
    id: 'push-test',
    name: '推送测试',
    description: '测试应用推送功能',
    iconName: 'Promotion',
    iconColor: '#f59e0b',
    iconBg: 'rgba(245, 158, 11, 0.1)',
    path: '/push_test',
    permissionKey: 'dashboard.com_api_commit.visible',
    statusIndicator: 'ready'
  },
  {
    id: 'ttmins-logs',
    name: 'TTmins日志',
    description: '连接 TikTok 小程序，实时查看 Console 与网络调试信息',
    iconName: 'DataLine',
    iconColor: '#06b6d4',
    iconBg: 'rgba(6, 182, 212, 0.11)',
    path: '/ttmins_logs',
    permissionKey: 'dashboard.com_api_commit.visible',
    statusIndicator: 'ready'
  },
  {
    id: 'ios-app-logs',
    name: 'iOS APP 日志',
    description: '连接 iOS APP 日志地址，实时解析运行与网络日志',
    iconName: 'Iphone',
    iconColor: '#0284c7',
    iconBg: 'rgba(2, 132, 199, 0.11)',
    path: '/ios_app_logs',
    permissionKey: 'dashboard.com_api_commit.visible',
    statusIndicator: 'ready'
  },
  {
    id: 'drama-lookup',
    name: '剧集查询',
    description: '用剧集编号或长 ID 查找 BytePlus 媒资库分组和剧集信息',
    iconName: 'Search',
    iconColor: '#4f46e5',
    iconBg: 'rgba(79, 70, 229, 0.1)',
    path: '/drama_lookup',
    permissionKey: 'dashboard.com_api_commit.visible',
    statusIndicator: 'ready'
  },
  {
    id: 'rest-client',
    name: 'REST 客户端',
    description: '快速 API 调试与测试工具。',
    iconName: 'Setting',
    iconColor: '#6366f1',
    iconBg: 'rgba(99, 102, 241, 0.1)',
    statusIndicator: 'on-hold'
  },
  {
    id: 'cypress-runner',
    name: 'Cypress 运行器',
    description: '执行无头 UI 自动化测试套件。',
    iconName: 'VideoPlay',
    iconColor: '#ef4444',
    iconBg: 'rgba(239, 68, 68, 0.1)',
    statusIndicator: 'on-hold'
  },
  {
    id: 'load-generator',
    name: '负载生成器',
    description: '模拟并发流量进行压力测试。',
    iconName: 'Loading',
    iconColor: '#3b82f6',
    iconBg: 'rgba(59, 130, 246, 0.1)',
    statusIndicator: 'on-hold'
  },
  {
    id: 'query-optimizer',
    name: '查询优化器',
    description: '分析并重构慢 SQL 查询。',
    iconName: 'Document',
    iconColor: '#f59e0b',
    iconBg: 'rgba(245, 158, 11, 0.1)',
    statusIndicator: 'on-hold'
  },
  {
    id: 'check-duplicate',
    name: '测试剧集是否重复',
    description: '检测集数据中是否存在重复的drama_intld',
    iconName: 'Connection',
    iconColor: '#3b82f6',
    iconBg: 'rgba(59, 130, 246, 0.1)',
    statusIndicator: 'on-hold'
  },
  {
    id: 'check-online',
    name: '测试剧集是否上架和隐藏',
    description: '检查剧集的online和is_hidden状态',
    iconName: 'Switch',
    iconColor: '#8b5cf6',
    iconBg: 'rgba(139, 92, 246, 0.1)',
    statusIndicator: 'on-hold'
  },
  {
    id: 'check-parent',
    name: '测试剧集是否母剧去重',
    description: '检测母剧的去重情况',
    iconName: 'Filter',
    iconColor: '#10b981',
    iconBg: 'rgba(16, 185, 129, 0.1)',
    statusIndicator: 'on-hold'
  }
])

const perfTools = ref<ToolDef[]>([
  {
    id: 'web-stress-test',
    name: 'Web前端压测',
    description: '基于 Lighthouse 引擎，深度分析网页性能、可访问性及最佳实践。',
    iconName: 'Odometer',
    iconColor: '#f59e0b',
    iconBg: 'rgba(245, 158, 11, 0.1)',
    statusText: '性能就绪',
    permissionKey: 'dashboard.performance.visible'
  },
  {
    id: 'monkey-test',
    name: 'Monkey测试',
    description: '执行随机事件采样截图，并生成可点击的原子结构全息图谱。',
    iconName: 'Aim',
    iconColor: '#10b981',
    iconBg: 'rgba(16, 185, 129, 0.1)',
    statusText: 'Demo 就绪',
    permissionKey: 'dashboard.monkey_test.visible'
  },
  {
    id: 'latency-sim',
    name: '时延模拟器',
    description: '针对真实场景进行网络限速测试。',
    iconName: 'Clock',
    iconColor: '#6b7280',
    iconBg: 'rgba(107, 114, 128, 0.1)',
    statusText: '离线'
  },
  {
    id: 'resource-monitor',
    name: '资源监控器',
    description: '在测试运行时监控 CPU/内存占用。',
    iconName: 'Cpu',
    iconColor: '#3b82f6',
    iconBg: 'rgba(59, 130, 246, 0.1)',
    statusText: '监控激活'
  }
])

const canShowApiTools = computed(() => permissionStore.canAccess('dashboard.com_api_commit.visible'))
const visibleApiTools = computed(() => apiTools.value.filter(tool => permissionStore.canAccess(tool.permissionKey || 'dashboard.com_api_commit.visible')))
const captureTool: ToolDef = {
  id: 'network-capture', name: '网络抓包', description: '独立会话抓取网络请求，查看请求、响应与原始流量归档',
  iconName: 'Connection', iconColor: '#6366f1', iconBg: 'rgba(99, 102, 241, 0.1)',
  path: '/network_capture', permissionKey: 'dashboard.network_capture.visible', statusIndicator: 'ready'
}
// Break at the next grid row after Push Test, independently of responsive columns.
const canShowCapture = computed(() => permissionStore.canAccess(captureTool.permissionKey))
const apiColumns = shallowRef(4)
const updateApiColumns = () => { apiColumns.value = window.innerWidth <= 640 ? 1 : window.innerWidth <= 1100 ? 2 : 4 }
onMounted(() => { updateApiColumns(); window.addEventListener('resize', updateApiColumns) })
onBeforeUnmount(() => window.removeEventListener('resize', updateApiColumns))
const captureAfterID = computed(() => {
  const index = visibleApiTools.value.findIndex(tool => tool.id === 'push-test')
  if (index < 0) return ''
  const rowEnd = Math.min(visibleApiTools.value.length - 1, (Math.floor(index / apiColumns.value) + 1) * apiColumns.value - 1)
  return visibleApiTools.value[rowEnd]?.id
})
const canShowTestProcess = computed(() => permissionStore.canAccess('dashboard.test_process.visible'))
const canShowProjectTree = computed(() => permissionStore.canAccess('dashboard.project_tree.visible'))
const canShowSandboxAccounts = computed(() => permissionStore.canAccess('dashboard.sandbox_accounts.visible'))
const canShowUIAuto = computed(() => permissionStore.canAccess('dashboard.ui_auto.visible'))
const canShowTestCaseGen = computed(() => permissionStore.canAccess('dashboard.testcase_gen.visible'))
const canShowSkillify = computed(() => permissionStore.canAccess('dashboard.skillify.visible'))
const canShowPerformance = computed(() => permissionStore.canAccess('dashboard.performance.visible'))
const canShowMonkeyTest = computed(() => permissionStore.canAccess('dashboard.monkey_test.visible'))
const visiblePerfTools = computed(() => perfTools.value.filter((tool) => permissionStore.canAccess(tool.permissionKey)))
const canShowPerformanceSection = computed(() => canShowPerformance.value || canShowMonkeyTest.value)
const canShowJungle = computed(() => permissionStore.canAccess('dashboard.jungle.visible'))
const canShowNovelReader = computed(() => permissionStore.canAccess('dashboard.novel_reader.visible'))
const canShowVideoPlayer = computed(() => permissionStore.canAccess('dashboard.video_player.visible'))

</script>

<template>
  <div class="dashboard">
    <!-- ========== Recently Used ========== -->
    <div class="section">
      <div class="section-header">
        <div class="section-title-row">
          <div class="section-icon section-icon--blue">
            <el-icon :size="14"><component :is="Icons.Clock" /></el-icon>
          </div>
          <h2 class="section-title">最近使用</h2>
        </div>
        <a v-if="recentTools.length > 0" href="#" class="clear-link" @click.prevent="clearHistory">清除历史</a>
      </div>

      <div v-if="visibleRecentTools.length === 0" class="card-grid card-grid--4">
        <div class="tool-card tool-card--empty">
          <div class="tool-card__top">
            <div class="tool-card__icon recent-empty-icon">
              <el-icon :size="22" color="#3b82f6">
                <component :is="Icons.Clock" />
              </el-icon>
            </div>
          </div>
          <h3 class="tool-card__name">暂无最近使用</h3>
          <p class="tool-card__desc">从下方工具卡片打开一次后，这里会自动显示常用入口。</p>
          <div class="tool-card__footer tool-card__footer--launch">
            <button class="launch-btn launch-btn--disabled" disabled>
              等待使用记录
            </button>
          </div>
        </div>
      </div>

      <div v-else class="card-grid card-grid--4">
        <div
          v-for="tool in visibleRecentTools"
          :key="tool.id"
          class="tool-card tool-card--launch"
        >
          <div class="tool-card__top">
            <div class="tool-card__icon" :style="{ background: tool.iconBg }">
              <el-icon :size="22" :color="tool.iconColor">
                <component :is="Icons[tool.iconName as keyof typeof Icons]" />
              </el-icon>
            </div>
          </div>
          <h3 class="tool-card__name">{{ tool.name }}</h3>
          <p class="tool-card__desc">{{ tool.description }}</p>
          <div class="tool-card__footer tool-card__footer--launch">
            <button class="launch-btn" @click="handleLaunch(tool)">
              启动
            </button>
          </div>
        </div>
      </div>
    </div>

    <!-- ========== API Tools ========== -->
    <div v-if="canShowApiTools || canShowCapture" class="section">
      <div class="section-header">
        <div class="section-title-row">
          <div class="section-icon section-icon--indigo">
            <el-icon :size="14"><component :is="Icons.Connection" /></el-icon>
          </div>
          <h2 class="section-title">API 工具</h2>
        </div>
      </div>

      <div class="card-grid card-grid--4 capture-api-grid">
        <template v-for="tool in visibleApiTools" :key="tool.id">
        <div
          class="tool-card"
        >
          <div class="tool-card__top">
            <div class="tool-card__icon" :style="{ background: tool.iconBg }">
              <el-icon :size="20" :color="tool.iconColor">
                <component :is="Icons[tool.iconName as keyof typeof Icons]" />
              </el-icon>
            </div>
          </div>
          <h3 class="tool-card__name">{{ tool.name }}</h3>
          <p class="tool-card__desc">{{ tool.description }}</p>
          <div class="tool-card__footer">
            <div class="status-indicator">
              <span v-if="tool.statusIndicator === 'ready'" class="ready-text">
                就绪
              </span>
              <span v-else-if="tool.statusIndicator === 'on-hold'" class="on-hold-text">
                挂起
              </span>
            </div>
            <a href="#" class="open-link" @click.prevent="handleLaunch(tool)">打开</a>
          </div>
        </div>
        <div v-if="tool.id === captureAfterID && canShowCapture" class="tool-card capture-entry">
          <div class="tool-card__top"><div class="tool-card__icon" :style="{ background: captureTool.iconBg }"><el-icon :size="20" :color="captureTool.iconColor"><Icons.Connection /></el-icon></div></div>
          <h3 class="tool-card__name">{{ captureTool.name }}</h3><p class="tool-card__desc">{{ captureTool.description }}</p>
          <div class="tool-card__footer"><span class="ready-text">独立会话</span><router-link :to="captureTool.path!" class="open-link" @click="addToRecent(captureTool)">打开</router-link></div>
        </div>
        </template>
        <div v-if="!canShowApiTools && canShowCapture" class="tool-card capture-entry">
          <div class="tool-card__top"><div class="tool-card__icon" :style="{ background: captureTool.iconBg }"><el-icon :size="20" :color="captureTool.iconColor"><Icons.Connection /></el-icon></div></div>
          <h3 class="tool-card__name">{{ captureTool.name }}</h3><p class="tool-card__desc">{{ captureTool.description }}</p>
          <div class="tool-card__footer"><span class="ready-text">独立会话</span><router-link :to="captureTool.path!" class="open-link" @click="addToRecent(captureTool)">打开</router-link></div>
        </div>
      </div>

    </div>
 
    <!-- ========== Test Process Tools ========== -->
    <div v-if="canShowTestProcess || canShowProjectTree || canShowSandboxAccounts" class="section">
      <div class="section-header">
        <div class="section-title-row">
          <div class="section-icon section-icon--orange">
            <el-icon :size="14"><component :is="Icons.Tickets" /></el-icon>
          </div>
          <h2 class="section-title">测试流程工具</h2>
        </div>
      </div>

      <div class="card-grid card-grid--4">
        <div v-if="canShowTestProcess" class="tool-card">
          <div class="tool-card__top">
            <div class="tool-card__icon" style="background: rgba(245, 158, 11, 0.1)">
              <el-icon :size="20" color="#f59e0b"><component :is="Icons.Tickets" /></el-icon>
            </div>
          </div>
          <h3 class="tool-card__name">必测流程验证</h3>
          <p class="tool-card__desc">管理与跟踪核心业务流程的测试状态（思维导图模式）</p>
          <div class="tool-card__footer">
            <span class="ready-text">V1.0</span>
            <a
              href="#"
              class="open-link"
              @click.prevent="handleRouteLaunch('/test_process', {
                id: 'test-process',
                name: '必测流程验证',
                description: '管理与跟踪核心业务流程的测试状态（思维导图模式）',
                iconName: 'Tickets',
                iconColor: '#f59e0b',
                iconBg: 'rgba(245, 158, 11, 0.1)'
              })"
            >打开</a>
          </div>
        </div>

        <div v-if="canShowProjectTree" class="tool-card">
          <div class="tool-card__top">
            <div class="tool-card__icon" style="background: rgba(37, 99, 235, 0.1)">
              <el-icon :size="20" color="#2563eb"><component :is="Icons.Share" /></el-icon>
            </div>
          </div>
          <h3 class="tool-card__name">项目树</h3>
          <p class="tool-card__desc">{{ projectTreeDescription }}</p>
          <div class="tool-card__footer">
            <span class="ready-text">V0.1</span>
            <a
              href="#"
              class="open-link"
              @click.prevent="handleRouteLaunch('/test_process/project_tree', {
                id: 'acceptance-project-tree',
                name: '项目树',
                description: projectTreeDescription,
                iconName: 'Share',
                iconColor: '#2563eb',
                iconBg: 'rgba(37, 99, 235, 0.1)',
                permissionKey: 'dashboard.project_tree.visible'
              })"
            >打开</a>
          </div>
        </div>

        <div v-if="canShowSandboxAccounts" class="tool-card">
          <div class="tool-card__top">
            <div class="tool-card__icon" style="background: rgba(16, 185, 129, 0.12)">
              <el-icon :size="20" color="#10b981"><component :is="Icons.User" /></el-icon>
            </div>
          </div>
          <h3 class="tool-card__name">测试账号管理</h3>
          <p class="tool-card__desc">集中查看与管理测试流程中使用的沙盒账号与数说测试账号</p>
          <div class="tool-card__footer">
            <span class="ready-text">V0.1</span>
            <a
              href="#"
              class="open-link"
              @click.prevent="handleRouteLaunch('/sandbox_accounts', {
                id: 'sandbox-accounts',
                name: '测试账号管理',
                description: '集中查看与管理测试流程中使用的沙盒账号与数说测试账号',
                iconName: 'User',
                iconColor: '#10b981',
                iconBg: 'rgba(16, 185, 129, 0.12)'
              })"
            >打开</a>
          </div>
        </div>
      </div>
    </div>

    <!-- ========== UI Automation Workspace ========== -->
    <div v-if="canShowUIAuto || canShowTestCaseGen || canShowSkillify" class="section">
      <div class="section-header">
        <div class="section-title-row">
          <div class="section-icon section-icon--purple">
            <el-icon :size="14"><component :is="Icons.Monitor" /></el-icon>
          </div>
          <h2 class="section-title">UI 自动化</h2>
        </div>
      </div>
 
      <div class="card-grid card-grid--4">
        <div v-if="canShowUIAuto" class="tool-card">
          <div class="tool-card__top">
            <div class="tool-card__icon" style="background: rgba(139, 92, 246, 0.1)">
              <el-icon :size="20" color="#8b5cf6"><component :is="Icons.Monitor" /></el-icon>
            </div>
          </div>
          <h3 class="tool-card__name">UI 自动化工作台</h3>
          <p class="tool-card__desc">基于 Playwright 引擎的可视化 UI 自动化编排与执行平台</p>
          <div class="tool-card__footer">
            <span class="ready-text">V1.0</span>
            <a
              href="#"
              class="open-link"
              @click.prevent="handleRouteLaunch('/ui_auto', {
                id: 'ui-auto',
                name: 'UI 自动化工作台',
                description: '基于 Playwright 引擎的可视化 UI 自动化编排与执行平台',
                iconName: 'Monitor',
                iconColor: '#8b5cf6',
                iconBg: 'rgba(139, 92, 246, 0.1)'
              })"
            >打开</a>
          </div>
        </div>

        <!-- TestCase Generation Card -->
        <div v-if="canShowTestCaseGen" class="tool-card">
          <div class="tool-card__top">
            <div class="tool-card__icon" style="background: rgba(139, 92, 246, 0.1)">
              <el-icon :size="20" color="#8b5cf6"><component :is="Icons.Notebook" /></el-icon>
            </div>
          </div>
          <h3 class="tool-card__name">测试用例生成</h3>
          <p class="tool-card__desc">基于需求自动生成覆盖正向、逆向、异常、并发的测试用例</p>
          <div class="tool-card__footer">
            <span class="ready-text">V1.0</span>
            <a
              href="#"
              class="open-link"
              @click.prevent="handleRouteLaunch('/testcase_gen/new', {
                id: 'testcase-gen',
                name: '测试用例生成',
                description: '基于需求自动生成覆盖正向、逆向、异常、并发的测试用例',
                iconName: 'Notebook',
                iconColor: '#8b5cf6',
                iconBg: 'rgba(139, 92, 246, 0.1)'
              })"
            >打开</a>
          </div>
        </div>

        <div v-if="canShowSkillify" class="tool-card">
          <div class="tool-card__top">
            <div class="tool-card__icon" style="background: rgba(99, 102, 241, 0.1)">
              <el-icon :size="20" color="#6366f1"><component :is="Icons.MagicStick" /></el-icon>
            </div>
          </div>
          <h3 class="tool-card__name">节点Skill化工具</h3>
          <p class="tool-card__desc">自动化将测试节点转化为可重用的原子 Skill 组件</p>
          <div class="tool-card__footer">
            <span class="ready-text">V1.0</span>
            <a
              href="#"
              class="open-link"
              @click.prevent="handleRouteLaunch('/skillify', {
                id: 'skillify',
                name: '节点Skill化工具',
                description: '自动化将测试节点转化为可重用的原子 Skill 组件',
                iconName: 'MagicStick',
                iconColor: '#6366f1',
                iconBg: 'rgba(99, 102, 241, 0.1)'
              })"
            >打开</a>
          </div>
        </div>
      </div>
    </div>

    <!-- ========== Performance ========== -->
    <div v-if="canShowPerformanceSection" class="section">
      <div class="section-header">
        <div class="section-title-row">
          <div class="section-icon section-icon--green">
            <el-icon :size="14"><component :is="Icons.Cpu" /></el-icon>
          </div>
          <h2 class="section-title">性能测试</h2>
        </div>
      </div>

      <div class="card-grid card-grid--4">
        <div
          v-for="tool in visiblePerfTools"
          :key="tool.id"
          class="tool-card"
        >
          <div class="tool-card__top">
            <div class="tool-card__icon" :style="{ background: tool.iconBg }">
              <el-icon :size="20" :color="tool.iconColor">
                <component :is="Icons[tool.iconName as keyof typeof Icons]" />
              </el-icon>
            </div>
          </div>
          <h3 class="tool-card__name">{{ tool.name }}</h3>
          <p class="tool-card__desc">{{ tool.description }}</p>
          <div class="tool-card__footer">
            <span class="extra-text">{{ tool.statusText }}</span>
            <a href="#" class="open-link" @click.prevent="handleLaunch(tool)">打开</a>
          </div>
        </div>
      </div>
    </div>

    <!-- ========== Other Extensions ========== -->
    <div v-if="canShowJungle || canShowNovelReader || canShowVideoPlayer" class="section">
      <div class="section-header">
        <div class="section-title-row">
          <div class="section-icon section-icon--teal">
            <el-icon :size="14"><component :is="Icons.Grid" /></el-icon>
          </div>
          <h2 class="section-title">其他拓展</h2>
        </div>
      </div>

      <div class="card-grid card-grid--4">
        <div v-if="canShowJungle" class="tool-card">
          <div class="tool-card__top">
            <div class="tool-card__icon" style="background: rgba(20, 184, 166, 0.12)">
              <el-icon :size="20" color="#14b8a6"><component :is="Icons.Grid" /></el-icon>
            </div>
          </div>
          <h3 class="tool-card__name">斗兽棋</h3>
          <p class="tool-card__desc">休闲类游戏自动化策略验证（实验性功能）</p>
          <div class="tool-card__footer">
            <span class="ready-text">V0.1-Beta</span>
            <a
              href="#"
              class="open-link"
              @click.prevent="handleRouteLaunch('/ui_auto_jungle', {
                id: 'jungle-chess',
                name: '斗兽棋',
                description: '休闲类游戏自动化策略验证（实验性功能）',
                iconName: 'Grid',
                iconColor: '#14b8a6',
                iconBg: 'rgba(20, 184, 166, 0.12)'
              })"
            >打开</a>
          </div>
        </div>

        <div v-if="canShowNovelReader" class="tool-card">
          <div class="tool-card__top">
            <div class="tool-card__icon" style="background: rgba(20, 184, 166, 0.12)">
              <el-icon :size="20" color="#0f766e"><component :is="Icons.Reading" /></el-icon>
            </div>
          </div>
          <h3 class="tool-card__name">小说阅读器</h3>
          <p class="tool-card__desc">打开本地 TXT 小说，自动解析章节并进入沉浸式阅读</p>
          <div class="tool-card__footer">
            <span class="ready-text">本地可用</span>
            <a
              href="#"
              class="open-link"
              @click.prevent="handleRouteLaunch('/novel_reader', {
                id: 'novel-reader',
                name: '小说阅读器',
                description: '打开本地 TXT 小说，自动解析章节并进入沉浸式阅读',
                iconName: 'Reading',
                iconColor: '#0f766e',
                iconBg: 'rgba(20, 184, 166, 0.12)'
              })"
            >打开</a>
          </div>
        </div>

        <div v-if="canShowVideoPlayer" class="tool-card">
          <div class="tool-card__top">
            <div class="tool-card__icon" style="background: rgba(14, 165, 233, 0.12)">
              <el-icon :size="20" color="#0284c7"><component :is="Icons.VideoCamera" /></el-icon>
            </div>
          </div>
          <h3 class="tool-card__name">视频播放器</h3>
          <p class="tool-card__desc">平台内打开 BBYS，并可切到摸鱼模式悬浮播放</p>
          <div class="tool-card__footer">
            <span class="ready-text">已恢复</span>
            <a
              href="#"
              class="open-link"
              @click.prevent="handleRouteLaunch('/video_player', {
                id: 'video-player',
                name: '视频播放器',
                description: '平台内打开 BBYS，并可切到摸鱼模式悬浮播放',
                iconName: 'VideoCamera',
                iconColor: '#0284c7',
                iconBg: 'rgba(14, 165, 233, 0.12)'
              })"
            >打开</a>
          </div>
        </div>

      </div>
    </div>
  </div>
</template>

<style scoped>
/* ==================== 页面容器 ==================== */
.dashboard {
  display: flex;
  flex-direction: column;
  gap: 32px;
  padding: 8px 0;
}

/* ==================== 分区头部 ==================== */
.section-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 16px;
}

.section-title-row {
  display: flex;
  align-items: center;
  gap: 10px;
}

.section-icon {
  width: 28px;
  height: 28px;
  border-radius: 8px;
  display: flex;
  align-items: center;
  justify-content: center;
  color: #fff;
}

.section-icon--blue { background: #3b82f6; }
.section-icon--indigo { background: #6366f1; }
.section-icon--orange { background: #f59e0b; }
.section-icon--teal { background: #14b8a6; }
.section-icon--green { background: #10b981; }

.section-title {
  font-size: 17px;
  font-weight: 700;
  color: #1e293b;
  margin: 0;
  letter-spacing: -0.2px;
}

.clear-link {
  font-size: 13px;
  color: #3b82f6;
  font-weight: 500;
  text-decoration: none;
  transition: color 0.2s;
}

.clear-link:hover {
  color: #2563eb;
}

/* ==================== 卡片网格 ==================== */
.card-grid {
  display: grid;
  gap: 16px;
}

.card-grid--4 {
  grid-template-columns: repeat(4, 1fr);
}
.capture-api-grid .capture-entry { grid-column-start: 1; }

/* ==================== 工具卡片 ==================== */
.tool-card {
  background: #ffffff;
  border: 1px solid #f0f0f0;
  border-radius: 14px;
  padding: 20px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  transition: box-shadow 0.25s ease, transform 0.2s ease;
  cursor: default;
  position: relative;
}

.tool-card:hover {
  box-shadow: 0 4px 20px rgba(0, 0, 0, 0.06);
  transform: translateY(-2px);
}

.tool-card--coming-soon {
  opacity: 0.6;
}

.tool-card--empty {
  cursor: default;
}

.tool-card--empty:hover {
  box-shadow: none;
  transform: none;
}

/* 卡片顶部：图标 + 状态 */
.tool-card__top {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  margin-bottom: 4px;
}

.tool-card__icon {
  width: 42px;
  height: 42px;
  border-radius: 12px;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.recent-empty-icon {
  background: rgba(59, 130, 246, 0.1);
}

/* 状态标签 */
.status-tag {
  font-size: 11px !important;
  font-weight: 600 !important;
  letter-spacing: 0.3px;
  border: none !important;
  padding: 0 10px !important;
  height: 22px !important;
}

/* 卡片名称 */
.tool-card__name {
  font-size: 15px;
  font-weight: 650;
  color: #1e293b;
  margin: 0;
  line-height: 1.3;
}

/* 卡片描述 */
.tool-card__desc {
  font-size: 12.5px;
  color: #94a3b8;
  margin: 0;
  line-height: 1.5;
  flex: 1;
}

/* 卡片底部 */
.tool-card__footer {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-top: 8px;
  padding-top: 0;
}

.tool-card__footer--launch {
  margin-top: 4px;
  padding-top: 12px;
  border-top: 1px solid #f5f5f5;
}

/* Launch 按钮 */
.launch-btn {
  width: 100%;
  padding: 9px 0;
  background: #f8f9fb;
  border: 1px solid #eef0f3;
  border-radius: 10px;
  font-size: 13.5px;
  font-weight: 600;
  color: #475569;
  cursor: pointer;
  transition: all 0.2s ease;
  letter-spacing: 0.1px;
}

.launch-btn:hover {
  background: #eef2ff;
  color: #3b82f6;
  border-color: #c7d2fe;
}

.launch-btn--disabled,
.launch-btn--disabled:hover {
  background: #f8f9fb;
  border-color: #eef0f3;
  color: #94a3b8;
  cursor: default;
}

/* Open 链接 */
.open-link {
  font-size: 13px;
  font-weight: 600;
  color: #3b82f6;
  text-decoration: none;
  transition: color 0.2s;
}

.open-link:hover {
  color: #2563eb;
}

/* Extra 文本 */
.extra-text {
  font-size: 12px;
  color: #94a3b8;
}

/* Ready 文本 */
.ready-text {
  font-size: 11px;
  font-weight: 700;
  color: #10b981;
  text-transform: uppercase;
  letter-spacing: 0.5px;
}

.on-hold-text {
  font-size: 11px;
  font-weight: 700;
  color: #ef4444;
  text-transform: uppercase;
  letter-spacing: 0.5px;
}

/* ==================== 状态指示器 ==================== */
.status-indicator {
  display: flex;
  align-items: center;
  gap: 6px;
}

/* Toggle 开关 */
.toggle-icon {
  display: flex;
  align-items: center;
  gap: 4px;
}

.toggle-track {
  width: 28px;
  height: 16px;
  background: #e2e8f0;
  border-radius: 8px;
  position: relative;
  transition: background 0.2s;
}

.toggle-track.active {
  background: #3b82f6;
}

.toggle-knob {
  width: 12px;
  height: 12px;
  background: #fff;
  border-radius: 50%;
  position: absolute;
  top: 2px;
  left: 2px;
  transition: transform 0.2s;
  box-shadow: 0 1px 3px rgba(0,0,0,0.15);
}

.toggle-knob.on {
  transform: translateX(12px);
}

/* 状态圆点 */
.status-dots {
  display: flex;
  align-items: center;
  gap: 5px;
}

.dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
}

.dot--red { background: #ef4444; }
.dot--gray { background: #d1d5db; }
.dot--green { background: #10b981; }

/* ==================== 响应式 ==================== */
@media (max-width: 1100px) {
  .card-grid--4 {
    grid-template-columns: repeat(2, 1fr);
  }
}

@media (max-width: 640px) {
  .card-grid--4 {
    grid-template-columns: 1fr;
  }
  .dashboard {
    gap: 24px;
  }
}
</style>
