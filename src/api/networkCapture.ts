import axios from 'axios'
import { buildBackendUrl } from '@/utils/runtimeUrl'
import type { CaptureInspection } from '@/views/NetworkCapture/expertTypes'
import type { CaptureRuleDocument, CaptureRuleVersion, CaptureRuleAsset, CaptureBreakpoint, CaptureMessageRef } from '@/views/NetworkCapture/debugTypes'

// Capture cancels in-flight polling on selection/unmount. Keep those normal
// cancellations out of the global request interceptor's error toasts.
const request = axios.create({ withCredentials: true, timeout: 15000, headers: { 'Content-Type': 'application/json' } })
request.interceptors.response.use(response => response.data, cause => {
 if (axios.isCancel(cause)) return Promise.reject(cause)
 return Promise.reject(new Error(cause?.response?.data?.error || '抓包服务暂不可用，请确认后端已加载新接口后重试'))
})

export interface CaptureSession {
 edited_archive_ready?: boolean
 id: string; name: string; state: string; listen_host: string; proxy_port: number
 kind: 'interactive' | 'automated'; created_at: string; flow_count: number; warning: string
}
export interface CaptureFlow {
 id: string; kind: string; method: string; url: string; response_status?: number
 has_websocket: boolean; message_count?: number; error?: string; started_at?: number
}
export interface CaptureHeader { name: string; value: string }
export interface CaptureBodyRef { state: string; raw_bytes: number; recorded_bytes: number; artifact_id?: string; sha256?: string }
export interface CaptureDetail extends CaptureFlow {
 request_headers?: CaptureHeader[]; response_headers?: CaptureHeader[]
 request_body?: CaptureBodyRef; response_body?: CaptureBodyRef
 extensions?: Record<string, unknown>; client?: string
 messages?: CaptureMessageRef[]; rule_trace?: { id: string; kind: string; phase: string; state?: string }[]
 rule_revision?: number; breakpoint?: { token: string; phase: string; state: string; deadline: number }
}
export interface CaptureLanHost { ip: string; interface: string }
export interface CaptureStatus {
	mobile_certificate_ready?: boolean
	lifecycle_ready?: boolean
	engine: string; version: string; target_version: string; runtime_ready: boolean; max_flows: number; native_expert_ready: boolean; native_inspection_ready?: boolean; http_delay_ready?: boolean; rule_history_ready?: boolean; file_mock_ready?: boolean; har_import_ready?: boolean; script_ready?: boolean; network_profile_ready?: boolean
	lan_hosts?: CaptureLanHost[]
	configured_lan_host?: string
	recommended_lan_host?: string
}
export interface CapturePreview {
 text: string; base64?: string; state: string; truncated?: boolean; raw_bytes?: number
 decoded_encoding?: string; decoded_bytes?: number; decode_warning?: string
}
export interface CaptureCertificateInfo { url: string; qr: string; subject: string; sha256: string; not_before: string; not_after: string }
export interface CaptureMobileGuideInfo { url: string; qr: string; proxy_host: string; proxy_port: number; device_ip: string; instructions: string; certificate?: CaptureCertificateInfo }
const endpoint = (path = '') => buildBackendUrl('/api/network-capture' + path)
export interface CaptureStorageUsage {host_bytes:number;host_files:number;volume_bytes:number|null;volume_state:'absent'|'measured'|'unavailable';flows:number;events:number;rule_versions:number}
export interface CaptureArchiveCheck {version:string;session_id:string;name:string;sha256:string;bytes:number;records:number;protocols:Record<string,number>;missing_bodies:number;health:'unknown'|'incomplete'|'complete'}
export const captureApi = {
 storage:(id:string,signal:AbortSignal)=>request.get<unknown,CaptureStorageUsage>(endpoint('/sessions/'+encodeURIComponent(id)+'/storage'),{signal,timeout:10000}),
 verifyArchive:(id:string,name:string,signal:AbortSignal)=>request.post<unknown,CaptureArchiveCheck>(endpoint('/sessions/'+encodeURIComponent(id)+'/verify-archive'),{name},{signal,timeout:35000}),
 reclaim:(id:string,signal:AbortSignal)=>request.delete<unknown,{reclaimed:boolean;session_id:string}>(endpoint('/sessions/'+encodeURIComponent(id)),{data:{confirm_session_id:id},signal,timeout:50000}),
 remove:(id:string)=>request.delete<unknown,{reclaimed:boolean;session_id:string}>(endpoint('/sessions/'+encodeURIComponent(id)),{data:{confirm_session_id:id},timeout:50000}),
 previewScript:(id:string,input:unknown,signal:AbortSignal)=>request.post<unknown,unknown>(endpoint('/sessions/'+encodeURIComponent(id)+'/script/preview'),input,{signal,timeout:6000}),
 mobileGuide:(id:string,signal:AbortSignal,host?:string)=>request.get<unknown,CaptureMobileGuideInfo>(endpoint('/sessions/'+encodeURIComponent(id)+'/mobile-guide'),{signal,params:host?{host}:undefined}),
 importHAR: (file:File,name:string,importID:string,signal:AbortSignal)=>{const data=new FormData();data.append('file',file);data.append('name',name);data.append('import_id',importID);return request.post<unknown,CaptureSession>(endpoint('/imports/har'),data,{signal,timeout:65000,headers:{'Content-Type':undefined}})},
 openNative: (id: string, signal: AbortSignal) => request.post<unknown, { port: number; ticket: string }>(endpoint('/sessions/' + encodeURIComponent(id) + '/native/open'), {}, { signal }),
 inspect: (id: string, flowID: string, signal: AbortSignal) => request.get<unknown, CaptureInspection>(endpoint('/sessions/' + encodeURIComponent(id) + '/expert'), { signal, params: { flow_id: flowID }, timeout: 9000 }),
 uploadAsset:(id:string,file:File,signal:AbortSignal)=> {
  const data=new FormData();data.append('file',file);data.append('content_type',file.type || 'application/octet-stream')
  return request.post<unknown,CaptureRuleAsset>(endpoint('/sessions/'+encodeURIComponent(id)+'/assets'),data,{signal,headers:{'Content-Type':undefined}})
 },
 status: (signal: AbortSignal) => request.get<unknown, CaptureStatus>(endpoint('/status'), { signal }),
 sessions: (signal: AbortSignal) => request.get<unknown, { items: CaptureSession[] }>(endpoint('/sessions'), { signal }),
 create: (data: { name: string; device_ip: string; kind: string }) => request.post<unknown, CaptureSession>(endpoint('/sessions'), data),
 start: (id: string) => request.post(endpoint('/sessions/' + encodeURIComponent(id) + '/start'), {}, { timeout: 20000 }),
 restart: (id: string) => request.post(endpoint('/sessions/' + encodeURIComponent(id) + '/restart'), {}, { timeout: 20000 }),
 stop: (id: string) => request.post(endpoint('/sessions/' + encodeURIComponent(id) + '/stop')),
 flows: (id: string, params: { page: number; q: string; kind: string }, signal: AbortSignal) =>
  request.get<unknown, { items: CaptureFlow[]; total: number }>(endpoint('/sessions/' + encodeURIComponent(id) + '/flows'), { params, signal }),
 detail: (id: string, flow: string, signal: AbortSignal) =>
  request.get<unknown, CaptureDetail>(endpoint('/sessions/' + encodeURIComponent(id) + '/flows/' + encodeURIComponent(flow)), { signal }),
 body: (id: string, flow: string, side: string, signal: AbortSignal, index?: number) =>
  request.get<unknown, CapturePreview>(endpoint('/sessions/' + encodeURIComponent(id) + '/flows/' + encodeURIComponent(flow) + '/body'), { params: { side, index }, signal }),
 rules: (id: string, signal: AbortSignal) => request.get<unknown, CaptureRuleDocument>(endpoint('/sessions/' + encodeURIComponent(id) + '/rules'), { signal }),
 ruleHistory: (id: string, signal: AbortSignal) => request.get<unknown, { items: CaptureRuleVersion[] }>(endpoint('/sessions/' + encodeURIComponent(id) + '/rules/versions'), { signal }),
 ruleVersion: (id: string, revision: number, signal: AbortSignal) => request.get<unknown, CaptureRuleDocument>(endpoint('/sessions/' + encodeURIComponent(id) + '/rules/versions/' + revision), { signal }),
 saveRules: (id: string, document: CaptureRuleDocument) => request.put<unknown, CaptureRuleDocument>(endpoint('/sessions/' + encodeURIComponent(id) + '/rules'), document),
 clone: (id: string) => request.post<unknown, CaptureSession>(endpoint('/sessions/' + encodeURIComponent(id) + '/clone'), {}),
 breakpoints: (id: string, signal: AbortSignal) => request.get<unknown, { items: CaptureBreakpoint[] }>(endpoint('/sessions/' + encodeURIComponent(id) + '/breakpoints'), { signal, timeout: 8000 }),
 control: (id: string, kind: string, payload: unknown) => request.post<unknown, { flow_id?: string }>(endpoint('/sessions/' + encodeURIComponent(id) + '/control'), { kind, payload }, { timeout: 12000 }),
 download: (id: string, kind: 'archive' | 'certificate' | 'har' | 'edited') => endpoint('/sessions/' + encodeURIComponent(id) + '/download?' + new URLSearchParams({ kind }))
}
export const captureStateLabels: Record<string, string> = {
 draft: '未启动', starting: '启动中', running: '采集中', stopped: '已停止', deleting:'回收待完成',
 failed: '启动/运行异常', interrupted: '连接已中断', stopping: '停止中'
}
export function captureIsActive(session?: CaptureSession) { return !!session && ['starting', 'running', 'stopping'].includes(session.state) }
