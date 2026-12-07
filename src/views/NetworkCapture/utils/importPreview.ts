import {parseProxyPinRules,parseProxyPinEnvironment,type ProxyPinPreview} from './proxyPinImport'
export const captureImportLimit = 8 * 1024 * 1024
export interface CaptureHarPreviewRow { index: number; method: string; url: string; status: number | null; bodyBytes: number | null }
export type CaptureImportPreview =
 | { kind: 'har'; total: number; rows: CaptureHarPreviewRow[]; invalid: number; warnings: string[] }
 | { kind: 'environment'; variables: Record<string, string>; warnings: string[] }
 | ProxyPinPreview
const encoder = new TextEncoder()
const object = (value: unknown): value is Record<string, unknown> => !!value && typeof value === 'object' && !Array.isArray(value)
const reserved = new Set(['__proto__', 'prototype', 'constructor'])
export function validateImportedVariables(value: unknown): Record<string, string> {
 if (!object(value) || Object.keys(value).length > 32) throw new Error('环境变量必须是最多32项的字符串 JSON 对象')
 const result: Record<string, string> = Object.create(null)
 for (const [key, item] of Object.entries(value)) {
  if (!/^[a-zA-Z_][a-zA-Z0-9_]{0,63}$/.test(key) || reserved.has(key) || typeof item !== 'string' || encoder.encode(item).length > 8192) throw new Error('变量名或值不符合要求：名称最长64位，不能使用保留键，值为最多8KiB的字符串')
  result[key] = item
 }
 if (encoder.encode(JSON.stringify(result)).length > 64 * 1024) throw new Error('环境变量总大小不能超过64KiB')
 return result
}
function previewURL(value: unknown): string {
 if (typeof value !== 'string' || value.length > 32768) throw new Error('invalid URL')
 const url = new URL(value)
 if (!['http:', 'https:'].includes(url.protocol)) throw new Error('unsupported protocol')
 // Do not expose HAR credentials or query values in the metadata-only preview.
 return (url.origin + url.pathname + (url.search ? '?[查询参数已隐藏]' : '')).slice(0, 2048)
}
export function parseCaptureImport(text: string): CaptureImportPreview {
 if (encoder.encode(text).length > captureImportLimit) throw new Error('文件不能超过8MiB')
 let data: unknown
 try { data = JSON.parse(text) } catch { throw new Error('文件不是有效的 JSON，未导入任何内容') }
 if (!object(data)) throw new Error('仅支持 HAR 1.2 或字符串环境变量 JSON')
 if (Object.prototype.hasOwnProperty.call(data, 'log')) {
  const log = data.log
  if (!object(log) || log.version !== '1.2' || !Array.isArray(log.entries)) throw new Error('HAR 结构无效，仅支持 log.version=1.2 且含 entries 数组')
  if (log.entries.length > 5000) throw new Error('HAR 最多预览5000条，请先拆分文件')
  let invalid = 0
  const rows: CaptureHarPreviewRow[] = []
  for (const [index, entry] of log.entries.entries()) {
   if (!object(entry) || !object(entry.request) || !object(entry.response)) { invalid++; continue }
   try {
    const request = entry.request, response = entry.response
    if (typeof request.method !== 'string' || !/^[A-Z]{1,32}$/.test(request.method)) throw new Error('invalid method')
    const status = typeof response.status === 'number' && Number.isInteger(response.status) && response.status >= 0 && response.status <= 599 ? response.status : null
    const size = response.bodySize
    rows.push({ index: index + 1, method: request.method, url: previewURL(request.url), status, bodyBytes: typeof size === 'number' && Number.isSafeInteger(size) && size >= 0 ? size : null })
   } catch { invalid++ }
  }
  return { kind: 'har', total: log.entries.length, rows, invalid, warnings: ['仅本地概要预览：不写入抓包历史、不重放、不发起任何 HAR 内请求。', 'Headers、Cookies、正文、时序及自定义扩展未导入；URL认证、查询值和片段不显示。HAR不包含完整TCP/UDP/WebSocket流量。', ...(invalid ? [`${invalid}条条目结构或URL不支持，已明确跳过；其余条目的空状态码/大小表示未知。`] : [])] }
 }
 if (Array.isArray(data.environments)) {const value=parseProxyPinEnvironment(data);return {kind:'environment',variables:validateImportedVariables(value.variables),warnings:value.warnings}}
 if (Array.isArray(data.rules) && typeof data.enabled==='boolean')return parseProxyPinRules(data)
 const keys = Object.keys(data)
 const variables = keys.length === 1 && keys[0] === 'variables' ? data.variables : data
 return { kind: 'environment', variables: validateImportedVariables(variables), warnings: ['只支持纯字符串对象，或仅含 variables 的对象；不是 ProxyPin / Postman 配置转换器，不执行脚本。', '带入只合并到未保存的变量草稿；同名值会替换，规则不变，仍需手动保存配置版本。变量可能敏感，请勿分享。'] }
}
