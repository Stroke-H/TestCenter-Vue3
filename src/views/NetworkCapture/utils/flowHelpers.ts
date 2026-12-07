import type { CaptureDetail, CaptureFlow, CapturePreview } from '@/api/networkCapture'

export interface ParsedFlowUrl {
 host: string
 pathWithQuery: string
 queryParams: { name: string; value: string }[]
 isHttps: boolean
}

export function parseFlowUrl(rawUrl: string): ParsedFlowUrl {
 if (!rawUrl) return { host: '—', pathWithQuery: '—', queryParams: [], isHttps: false }
 try {
  const parsed = new URL(rawUrl)
  const queryParams: { name: string; value: string }[] = []
  parsed.searchParams.forEach((value, name) => {
   queryParams.push({ name, value })
  })
  return {
   host: parsed.host || '—',
   pathWithQuery: (parsed.pathname || '/') + parsed.search,
   queryParams,
   isHttps: parsed.protocol === 'https:' || parsed.protocol === 'wss:',
  }
 } catch {
  return { host: '—', pathWithQuery: rawUrl, queryParams: [], isHttps: rawUrl.startsWith('https:') }
 }
}

export function statusTagType(flow: CaptureFlow): 'success' | 'warning' | 'danger' | 'info' {
 if (flow.error) return 'danger'
 const status = flow.response_status ?? 0
 if (status >= 500) return 'danger'
 if (status >= 400) return 'warning'
 if (status >= 300) return 'info'
 if (status >= 200) return 'success'
 return 'info'
}

export function methodClass(method?: string): string {
 switch ((method || '').toUpperCase()) {
  case 'GET':
   return 'is-get'
  case 'POST':
   return 'is-post'
  case 'PUT':
  case 'PATCH':
   return 'is-put'
  case 'DELETE':
   return 'is-delete'
  default:
   return 'is-other'
 }
}

export function diagnoseFlowError(error?: string): string {
 if (!error) return ''
 const lower = error.toLowerCase()
 if (lower.includes('tls') || lower.includes('certificate') || lower.includes('handshake') || lower.includes('ssl')) {
  return '疑似证书未信任或 App 启用了 SSL Pinning：请确认手机已在“设置 -> 通用 -> 关于本机 -> 证书信任设置”中开启完全信任；若仅单个 App 失败且系统浏览器正常，则多为应用证书绑定。'
 }
 if (lower.includes('timeout') || lower.includes('timed out')) {
  return '上游连接或响应超时：请检查目标服务器连通性、手机与 Mac 代理端口互通及本机外网代理分流设置。'
 }
 if (lower.includes('reset') || lower.includes('eof') || lower.includes('killed') || lower.includes('aborted')) {
  return '连接被中断或由断点中止：可能是客户端主动取消请求、断点超时中止或网络切换导致。'
 }
 return '连接异常：请查看下方协议详情中的错误原文与规则执行记录。'
}

export function tryFormatJson(raw?: string): { isJson: boolean; formatted: string } {
 if (!raw) return { isJson: false, formatted: '' }
 const trimmed = raw.trim()
 if (!(trimmed.startsWith('{') || trimmed.startsWith('['))) {
  return { isJson: false, formatted: raw }
 }
 try {
  return { isJson: true, formatted: JSON.stringify(JSON.parse(trimmed), null, 2) }
 } catch {
  return { isJson: false, formatted: raw }
 }
}

export interface AdaptiveBodyResult {
 mode: 'json' | 'form' | 'markup' | 'text'
 label: string
 formatted: string
 formParams: { name: string; value: string }[]
}

export function formatAdaptiveBody(
 raw?: string,
 headers?: { name: string; value: string }[],
 enableFormat = true
): AdaptiveBodyResult {
 if (!raw) return { mode: 'text', label: '空正文', formatted: '', formParams: [] }
 const contentType =
  headers?.find(h => h.name.toLowerCase() === 'content-type')?.value?.toLowerCase() || ''
 const jsonResult = tryFormatJson(raw)
 if (jsonResult.isJson) {
  return {
   mode: 'json',
   label: 'JSON',
   formatted: enableFormat ? jsonResult.formatted : raw,
   formParams: [],
  }
 }
 const isFormType = contentType.includes('application/x-www-form-urlencoded')
 if (isFormType || (!contentType && /^[^=\s&]+=[^&\n]*(?:&[^=\s&]+=[^&\n]*)*$/.test(raw.trim()))) {
  const params = new URLSearchParams(raw.trim())
  const formParams: { name: string; value: string }[] = []
  params.forEach((value, name) => formParams.push({ name, value }))
  if (formParams.length > 0) {
   return {
    mode: 'form',
    label: 'Form 表单',
    formatted: raw,
    formParams,
   }
  }
 }
 if (contentType.includes('html') || contentType.includes('xml')) {
  return { mode: 'markup', label: contentType.includes('xml') ? 'XML' : 'HTML', formatted: raw, formParams: [] }
 }
 return { mode: 'text', label: '文本', formatted: raw, formParams: [] }
}

function shellQuote(value: string): string {
 return `'${value.replace(/'/g, `'\\''`)}'`
}

export function buildCurlCommand(detail: CaptureDetail, requestBody?: CapturePreview): string {
 const lines = [`curl -X ${shellQuote(detail.method || 'GET')} ${shellQuote(detail.url || '')}`]
 const skipHeaders = new Set(['content-length', 'host', ':authority', ':method', ':path', ':scheme'])
 for (const header of detail.request_headers || []) {
  if (skipHeaders.has(header.name.toLowerCase())) continue
  lines.push(`  -H ${shellQuote(`${header.name}: ${header.value}`)}`)
 }
 if (requestBody?.text) {
  lines.push(`  --data-raw ${shellQuote(requestBody.text)}`)
 }
 return lines.join(' \\\n')
}

export async function copyToClipboard(text: string): Promise<boolean> {
 if (!text) return false
 try {
  if (navigator.clipboard?.writeText) {
   await navigator.clipboard.writeText(text)
   return true
  }
 } catch { /* fallback below */ }
 try {
  const area = document.createElement('textarea')
  area.value = text
  area.style.position = 'fixed'
  area.style.opacity = '0'
  document.body.appendChild(area)
  area.select()
  const ok = document.execCommand('copy')
  document.body.removeChild(area)
  return ok
 } catch {
  return false
 }
}
