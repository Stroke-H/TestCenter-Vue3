/// <reference lib="webworker" />
import { captureImportLimit, parseCaptureImport } from '../utils/importPreview'
const scope = self as unknown as DedicatedWorkerGlobalScope
scope.onmessage = async (event: MessageEvent<File>) => {
 try {
  const file = event.data
  if (!(file instanceof File) || file.size > captureImportLimit) throw new Error('请选择不超过8MiB的 JSON / HAR 文件')
  scope.postMessage({ result: parseCaptureImport(await file.text()) })
 } catch (cause) { scope.postMessage({ error: cause instanceof Error ? cause.message : '解析失败，未导入任何内容' }) }
}
