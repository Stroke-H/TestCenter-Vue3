/// <reference lib="webworker" />
import { CaptureDecoder, type CaptureDecodeInput, type CaptureDecoderKeyInput } from '../utils/bodyDecoder'
const scope = self as unknown as DedicatedWorkerGlobalScope
const decoder = new CaptureDecoder(scope.isSecureContext ? scope.crypto?.subtle : undefined)
let busy = false
setInterval(() => decoder.references(), 10000)
scope.onmessage = async (event: MessageEvent<{ id: number; kind: string; payload: unknown }>) => {
 const { id, kind, payload } = event.data
 if (!Number.isSafeInteger(id) || busy) return
 busy = true
 try {
  let result
  if (kind === 'decode') result = await decoder.decode(payload as CaptureDecodeInput)
  else if (kind === 'add') await decoder.add(payload as CaptureDecoderKeyInput)
  else if (kind === 'remove' && typeof payload === 'string') decoder.remove(payload)
  else if (kind === 'clear') decoder.clear()
  else throw new Error('不支持的本地解码操作')
  scope.postMessage({ id, result, keys: decoder.references() })
 } catch (cause) { scope.postMessage({ id, error: cause instanceof Error ? cause.message : '本地解码失败', keys: decoder.references() }) }
 finally { busy = false }
}
