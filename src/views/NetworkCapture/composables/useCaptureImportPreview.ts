import { onBeforeUnmount, shallowRef } from 'vue'
import { captureImportLimit, type CaptureImportPreview } from '../utils/importPreview'
export function useCaptureImportPreview() {
 const result = shallowRef<CaptureImportPreview>()
 const file = shallowRef<File>()
 const loading = shallowRef(false), error = shallowRef('')
 let worker: Worker | undefined, timer: ReturnType<typeof setTimeout> | undefined, generation = 0
 function stop() { worker?.terminate(); worker = undefined; clearTimeout(timer); timer = undefined; loading.value = false }
 function reset() { generation++; stop(); result.value = undefined; error.value = '';file.value=undefined }
 function select(selected?: File) {
  reset()
  if (!selected) return
  if (selected.size > captureImportLimit) { error.value = '文件不能超过8MiB'; return }
  file.value=selected
  const expected = generation
  loading.value = true
  const fail = (message: string) => { if (expected !== generation) return; stop(); error.value = message }
  try {
   worker = new Worker(new URL('../workers/importPreview.worker.ts', import.meta.url), { type: 'module' })
   worker.onmessage = (event: MessageEvent<{ result?: CaptureImportPreview; error?: string }>) => {
    if (expected !== generation) return
    stop(); result.value = event.data.result; error.value = event.data.error || ''
   }
   worker.onerror = () => fail('浏览器无法解析此文件，未写入任何数据')
   worker.onmessageerror = () => fail('解析结果无法读取，未写入任何数据')
   timer = setTimeout(() => fail('解析超过3秒，已终止；请缩小文件后重试'), 3000)
   worker.postMessage(selected)
  } catch { fail('当前浏览器无法启动隔离解析，请使用支持 Web Worker 的浏览器') }
 }
 onBeforeUnmount(reset)
 return { result, file, loading, error, select, reset }
}
