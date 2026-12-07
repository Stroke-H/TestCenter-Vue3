import { onBeforeUnmount, shallowRef, watch } from 'vue'
import { captureApi } from '@/api/networkCapture'
import type { CaptureInspection } from '../expertTypes'
export function useCaptureInspection(context: () => { sessionID: string; flowID: string; active: boolean; open: boolean; ready: boolean }) {
 const data = shallowRef<CaptureInspection>(), busy = shallowRef(false), error = shallowRef('')
 let request: AbortController | undefined, disposed = false
 const key = () => JSON.stringify(context())
 function reset() { request?.abort(); request = undefined; data.value = undefined; busy.value = false; error.value = '' }
 async function load() {
  reset()
  const value = context(), expected = key()
  if (disposed || !value.open || !value.active || !value.ready || !value.sessionID) return
  const controller = new AbortController(); request = controller; busy.value = true
  try {
   const result = await captureApi.inspect(value.sessionID, value.flowID, controller.signal)
   if (!controller.signal.aborted && !disposed && expected === key()) data.value = result
  } catch (cause) {
   if (!controller.signal.aborted && !disposed && expected === key()) error.value = cause instanceof Error ? cause.message : '原生检查失败'
  } finally { if (request === controller) busy.value = false }
 }
 watch(key, reset, { flush: 'sync' })
 onBeforeUnmount(() => { disposed = true; reset() })
 return { data, busy, error, load }
}
