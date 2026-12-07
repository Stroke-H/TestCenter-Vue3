import type { CaptureHeader } from '@/api/networkCapture'
export type CaptureRuleKind = 'header' | 'body' | 'block' | 'mock' | 'mock_file' | 'map_remote' | 'host' | 'breakpoint' | 'delay' | 'script'
export interface CaptureRuleAsset { id:string; name:string; mime:string; size:number; sha256:string }
export interface CaptureRule {
 id: string; kind: CaptureRuleKind; enabled: boolean; phase: 'request' | 'response'
 dialect: 'mitmproxy' | 'host-exact'; filter: string; name?: string; value: string
 status?: number; timeout?: number; timeout_action?: 'resume' | 'abort'
 asset?: CaptureRuleAsset
}
export interface CaptureNetworkProfile {enabled:boolean;delay_ms:number;jitter_ms:number;loss_percent:number;upload_kbps:number;download_kbps:number}
export interface CaptureRuleDocument { revision: number; variables: Record<string, string>; rules: CaptureRule[]; network?:CaptureNetworkProfile }
export interface CaptureRuleVersion { revision: number; created_at: string; rule_count: number; variable_count: number }
export interface CaptureBreakpoint {
 id: string; token: string; phase: 'request' | 'response'; method: string; url: string
 deadline: number; state: string; rule_id: string
}
export interface CaptureRequestDraft { method: string; url: string; headers: CaptureHeader[]; body: string }
export interface CaptureMessageRef { artifact_id?: string; from_client: boolean; timestamp: number; state: string; raw_bytes: number }
export const captureRuleNames: Record<CaptureRuleKind, string> = {
 script:'JS请求 / 响应脚本',
 header: '修改 Header', body: '替换正文', block: '阻断请求', mock: '本地响应 / Mock',
 map_remote: 'Map Remote', host: '会话 Hosts', breakpoint: '断点', mock_file:'文件响应 / Map Local', delay: 'HTTP 延迟模拟'
}
export const emptyRuleDocument = (): CaptureRuleDocument => ({ revision: 0, variables: {}, rules: [] })
