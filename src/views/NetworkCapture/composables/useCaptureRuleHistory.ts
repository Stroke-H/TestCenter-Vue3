import { onBeforeUnmount, shallowRef, watch } from 'vue'
import { captureApi } from '@/api/networkCapture'
import type { CaptureRuleDocument, CaptureRuleVersion } from '../debugTypes'

export function useCaptureRuleHistory(sessionID: () => string, open: () => boolean, revision: () => number) {
 const items = shallowRef<CaptureRuleVersion[]>([])
 const selected = shallowRef<number>()
 const document = shallowRef<CaptureRuleDocument>()
 const loading = shallowRef(false)
 const detailLoading = shallowRef(false)
 const error = shallowRef('')
 let listRequest: AbortController | undefined, detailRequest: AbortController | undefined
 function reset() {
  listRequest?.abort(); detailRequest?.abort()
  items.value = []; document.value = undefined; selected.value = undefined
  loading.value = false; detailLoading.value = false; error.value = ''
 }
 async function select(value: number) {
  detailRequest?.abort(); document.value = undefined; selected.value = value; error.value = ''
  const id = sessionID(), request = new AbortController(); detailRequest = request; detailLoading.value = true
  try {
   const result = await captureApi.ruleVersion(id,value,request.signal)
   if (!request.signal.aborted && sessionID() === id) document.value = result
  } catch(cause) { if (!request.signal.aborted) error.value = cause instanceof Error ? cause.message : '读取历史配置失败' }
  finally { if (detailRequest === request) detailLoading.value = false }
 }
 async function load() {
  reset()
  if (!open() || !sessionID()) return
  const id = sessionID(), request = new AbortController(); listRequest = request; loading.value = true
  try {
   const result = await captureApi.ruleHistory(id,request.signal)
   if (request.signal.aborted || sessionID() !== id) return
   items.value = result.items
   if (result.items[0]) await select(result.items[0].revision)
  } catch(cause) { if (!request.signal.aborted) error.value = cause instanceof Error ? cause.message : '读取配置历史失败' }
  finally { if (listRequest === request) loading.value = false }
 }
 watch([sessionID,open,revision],load,{immediate:true})
 onBeforeUnmount(reset)
 return { items, selected, document, loading, detailLoading, error, select, load }
}
