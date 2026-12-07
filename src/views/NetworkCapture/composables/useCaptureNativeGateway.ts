import { onBeforeUnmount, shallowRef, watch } from 'vue'
import { captureApi } from '@/api/networkCapture'
import { buildCaptureNativeUrl } from '@/utils/runtimeUrl'
export function useCaptureNativeGateway(context: () => { sessionID: string; ready: boolean; active: boolean }) {
 const busy = shallowRef(false), error = shallowRef('')
 let request: AbortController | undefined, pending: Window | null = null, disposed = false
 const key = () => JSON.stringify(context())
 function reset() {
  request?.abort(); request = undefined; busy.value = false; error.value = ''
  try { if (pending && !pending.closed && pending.location.href === 'about:blank') pending.close() } catch { /* user navigated the window */ }
  pending = null
 }
 async function open() {
  const value = context(), expected = key()
  if (disposed || busy.value || !value.ready || !value.active || !value.sessionID) return
  const popup = window.open('about:blank', '_blank')
  if (!popup) { error.value = '浏览器阻止了新窗口，请允许本平台弹出窗口后再试'; return }
  popup.opener = null
  popup.document.title = '正在打开原生专家视图'
  popup.document.body.textContent = '正在连接当前会话…'
  pending = popup
  const controller = new AbortController(); request = controller; busy.value = true; error.value = ''
  try {
   const result = await captureApi.openNative(value.sessionID, controller.signal)
   if (disposed || controller.signal.aborted || expected !== key() || popup.closed) return
   if (popup.location.href !== 'about:blank') return
   const form = popup.document.createElement('form')
   form.method = 'POST'; form.action = buildCaptureNativeUrl(result.port) + '/bootstrap'
   const ticket = popup.document.createElement('input'); ticket.type = 'hidden'; ticket.name = 'ticket'; ticket.value = result.ticket
   form.append(ticket); popup.document.body.replaceChildren(form); form.submit()
   pending = null
  } catch (cause) {
   if (!controller.signal.aborted && !disposed && key() === expected) error.value = cause instanceof Error ? cause.message : '原生视图打开失败'
   try { if (!popup.closed && popup.location.href === 'about:blank') popup.close() } catch { /* user navigated */ }
  } finally { if (request === controller) { busy.value = false; pending = null } }
 }
 watch(key, reset, { flush: 'sync' })
 onBeforeUnmount(() => { disposed = true; reset() })
 return { busy, error, open }
}
