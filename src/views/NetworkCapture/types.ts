export type CaptureCategory = 'all' | 'capture' | 'debug' | 'extend'

export interface CaptureCapability {
  id: string
  title: string
  category: Exclude<CaptureCategory, 'all'>
  native: string
  platform: string
  limitation: string
}

// This is a documented baseline, not a detected-runtime capability response.
// Replace with the authenticated adapter response only after runtime validation.
export const captureBaseline = {
  engine: 'mitmproxy',
  targetVersion: '12.3.1',
  connected: false,
  label: '尚未连接运行时',
  description: '当前为第一期接入骨架。尚未安装或启动代理，不会接管本机与移动设备的网络。'
} as const

export const captureCapabilities: CaptureCapability[] = [
  { id: 'flows', title: '多协议流量', category: 'capture', native: '原生能力', platform: '待接入', limitation: 'HTTP / WebSocket / DNS / TCP / UDP 分类型承载；实际支持取决于模式与宿主。' },
  { id: 'archive', title: '原生归档与 HAR', category: 'capture', native: '原生能力', platform: '待接入', limitation: '保留原生流归档；HAR 仅承载 HTTP，不作为全部协议的备份格式。' },
  { id: 'expert', title: '原生专家视图', category: 'debug', native: 'mitmweb', platform: '待验证', limitation: '与工作台共享同一 worker；鉴权、XSRF 与 WebSocket 网关尚待验证。' },
  { id: 'rules', title: '规则 / 断点 / 重放', category: 'debug', native: '原生能力及限制', platform: '待接入', limitation: '保留原生过滤语法和命令；WebSocket、通用 TCP / UDP 等重放存在原生限制。' },
  { id: 'mobile', title: '移动设备连接', category: 'capture', native: 'Regular / WireGuard', platform: '待验证', limitation: '需要设备侧配置及明确授权；不自动安装证书，不保证绕过 App 证书绑定。' },
  { id: 'decode', title: 'AES 解码与环境变量', category: 'extend', native: 'Addon 扩展点', platform: '计划能力', limitation: '借鉴 ProxyPin 的交互。默认只读解码，不自动写回报文或持久化明文密钥。' },
  { id: 'scripts', title: 'JS 兼容与弱网', category: 'extend', native: '独立增强层', platform: '计划能力', limitation: '脚本需要隔离执行；HTTP 延迟/模拟失败不等于真实网络丢包。' }
]
