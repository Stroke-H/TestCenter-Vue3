import { onBeforeUnmount, shallowRef, watch } from 'vue'
import { captureApi } from '@/api/networkCapture'
import type { CaptureDecodedBody, CaptureDecodeInput, CaptureDecoderKeyInput, CaptureDecoderKeyRef } from '../utils/bodyDecoder'
export function useCaptureDecoder(context: () => { sessionID: string; flowID: string; side: 'request' | 'response' }) {
 const source = shallowRef(''), sourceEncoding = shallowRef(''), bodyLoaded = shallowRef(false)
 const result = shallowRef<CaptureDecodedBody>(), keys = shallowRef<CaptureDecoderKeyRef[]>([])
 const loading = shallowRef(false), busy = shallowRef(false), error = shallowRef('')
 let worker: Worker | undefined, request: AbortController | undefined, timer: ReturnType<typeof setTimeout> | undefined, serial = 0, generation = 0
 const key = () => JSON.stringify(context())
 function discardResult() { result.value = undefined; error.value = '' }
 function stopWorker() { worker?.terminate(); worker = undefined; clearTimeout(timer); timer = undefined; keys.value = []; busy.value = false }
 function reset() { generation++; request?.abort(); stopWorker(); source.value = ''; sourceEncoding.value = ''; bodyLoaded.value = false; loading.value = false; discardResult() }
 async function loadBody() {
  reset()
  const value = context(), expected = generation, controller = new AbortController(); request = controller; loading.value = true
  try {
   const preview = await captureApi.body(value.sessionID, value.flowID, value.side, controller.signal)
   if (controller.signal.aborted || expected !== generation) return
   if (preview.state !== 'complete' || preview.truncated) { error.value = '正文未完整保存或预览被截断，不能据此解码；请下载原生归档。'; return }
   source.value = preview.base64 || preview.text || ''; sourceEncoding.value = preview.base64 ? '原始字节的Base64表示' : '原始UTF-8文本'; bodyLoaded.value = true
  } catch (cause) { if (!controller.signal.aborted && expected === generation) error.value = cause instanceof Error ? cause.message : '正文读取失败' }
  finally { if (expected === generation) loading.value = false }
 }
 function send(kind: string, payload: unknown) {
  if (busy.value || loading.value || !bodyLoaded.value) return
  discardResult()
  const id = ++serial, expected = generation
  busy.value = true
  const fail = (message: string) => { if (expected !== generation) return; stopWorker(); error.value = message }
  try {
   if (!worker) worker = new Worker(new URL('../workers/bodyDecoder.worker.ts', import.meta.url), { type: 'module' })
   worker.onmessage = (event: MessageEvent<{ id: number; result?: CaptureDecodedBody; keys?: CaptureDecoderKeyRef[]; error?: string }>) => {
    if (expected !== generation || event.data.id !== id) return
    clearTimeout(timer); busy.value = false; result.value = event.data.result; keys.value = event.data.keys || []; error.value = event.data.error || ''
   }
   worker.onerror = () => fail('本地解码Worker异常，临时密钥已清除，请重试')
   worker.onmessageerror = () => fail('无法读取本地结果，临时密钥已清除')
   timer = setTimeout(() => fail('解码超过3秒，已终止并清除临时密钥'), 3000)
   worker.postMessage({ id, kind, payload })
  } catch { fail('当前浏览器无法启动本地解码Worker') }
 }
 watch(key, reset, { flush: 'sync' }); onBeforeUnmount(reset)
 return { source, sourceEncoding, bodyLoaded, result, keys, loading, busy, error, loadBody, reset, discardResult,
  decode: (input: Omit<CaptureDecodeInput, 'source'> & { source?: string }) => send('decode', { ...input, source: input.source ?? source.value }),
  addKey: (input: CaptureDecoderKeyInput) => send('add', input), removeKey: (id: string) => send('remove', id) }
}
