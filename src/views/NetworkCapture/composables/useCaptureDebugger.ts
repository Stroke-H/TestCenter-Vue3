import { onBeforeUnmount, onMounted, shallowRef, watch } from 'vue'
import { captureApi, captureIsActive, type CaptureSession } from '@/api/networkCapture'
import { emptyRuleDocument, type CaptureBreakpoint, type CaptureRuleDocument } from '../debugTypes'

export function useCaptureDebugger(session: () => CaptureSession | undefined, changed: (id?: string) => void) {
 const document = shallowRef<CaptureRuleDocument>(emptyRuleDocument())
 const breakpoints = shallowRef<CaptureBreakpoint[]>([])
 const busy = shallowRef(false)
 const error = shallowRef('')
 const notice = shallowRef('')
 let ruleRequest: AbortController | undefined
 let breakpointRequest: AbortController | undefined
 let polling = false
 let disposed = false
 let timer: ReturnType<typeof setInterval> | undefined
 const fail = (cause: unknown) => { error.value = cause instanceof Error ? cause.message : '调试操作失败' }
 async function loadRules() {
  error.value = ''
  ruleRequest?.abort()
  const id = session()?.id
  if (!id) { document.value = emptyRuleDocument(); return }
  const request = new AbortController(); ruleRequest = request
  try {
   const value = await captureApi.rules(id, request.signal)
   if (!request.signal.aborted) document.value = value
  } catch (cause) { if (!request.signal.aborted) fail(cause) }
 }
 async function poll() {
  if (polling || busy.value || !captureIsActive(session())) return
  const id = session()!.id
  const request = new AbortController(); breakpointRequest = request; polling = true
  try {
   const result = await captureApi.breakpoints(id, request.signal)
   if (!request.signal.aborted && session()?.id === id) breakpoints.value = result.items
  } catch (cause) { if (!request.signal.aborted) fail(cause) }
  finally { polling = false }
 }
 async function execute(kind: string, payload: unknown) {
  const id = session()?.id
  if (disposed || !id || busy.value) return false
  busy.value = true; error.value = ''; notice.value = ''
  try {
   const result = await captureApi.control(id, kind, payload)
   if (!disposed && session()?.id === id) {
    notice.value = kind.startsWith('request.') ? '请求已提交，请在流量列表查看结果；未自动重复发送。' : '断点操作已完成。'
    changed(result.flow_id)
   }
   return true
  } catch (cause) { if (!disposed && session()?.id === id) fail(cause); return false }
  finally { busy.value = false; void poll() }
 }
 async function save(documentToSave: CaptureRuleDocument) {
  const id = session()?.id
  if (disposed || !id || busy.value) return false
  busy.value = true; error.value = ''
  try {
   const value = await captureApi.saveRules(id, documentToSave)
   if (!disposed && session()?.id === id) { document.value = value; notice.value = '规则已保存，将在该会话启动时生效。' }
   return true
  } catch (cause) { if (!disposed && session()?.id === id) fail(cause); return false }
  finally { busy.value = false }
 }
 watch(() => session()?.id, () => {
  ruleRequest?.abort(); breakpointRequest?.abort()
  document.value = emptyRuleDocument(); breakpoints.value = []; error.value = ''; notice.value = ''
  void loadRules()
 }, { immediate: true })
 watch(() => session()?.state, () => {
  if (!captureIsActive(session())) { breakpointRequest?.abort(); breakpoints.value = [] }
  else void poll()
 })
 onMounted(() => { timer = setInterval(() => { if (!globalThis.document.hidden) void poll() }, 2000) })
 onBeforeUnmount(() => { disposed = true; clearInterval(timer); ruleRequest?.abort(); breakpointRequest?.abort() })
 return { document, breakpoints, busy, error, notice, loadRules, execute, save, poll }
}
