import { computed, onBeforeUnmount, onMounted, shallowRef, watch } from 'vue'
import { captureApi, captureIsActive, type CaptureSession, type CaptureFlow, type CaptureDetail, type CaptureStatus, type CapturePreview } from '@/api/networkCapture'

export function useCaptureWorkspace() {
 const status = shallowRef<CaptureStatus>()
 const sessions = shallowRef<CaptureSession[]>([])
 const selectedID = shallowRef('')
 const flows = shallowRef<CaptureFlow[]>([])
 const total = shallowRef(0)
 const page = shallowRef(1)
 const query = shallowRef('')
 const kind = shallowRef('')
 const appliedQuery = shallowRef('')
 const appliedKind = shallowRef('')
 const paused = shallowRef(false)
 const busy = shallowRef(false)
 const loading = shallowRef(false)
 const error = shallowRef('')
 const detail = shallowRef<CaptureDetail>()
 const preview = shallowRef<CapturePreview>()
 const detailLoading = shallowRef(false)
 const bodyLoading = shallowRef(false)
 const selectedHost = shallowRef('')
 const selected = computed(() => sessions.value.find(item => item.id === selectedID.value))
 let sessionRequest: AbortController | undefined
 let flowRequest: AbortController | undefined
 let detailRequest: AbortController | undefined
 let bodyRequest: AbortController | undefined
 let timer: ReturnType<typeof setInterval> | undefined
 let disposed = false
 let refreshing = false

 function fail(cause: unknown) {
  error.value = cause instanceof Error ? cause.message : '暂时无法读取抓包数据'
 }
 function resetBody() { bodyRequest?.abort(); preview.value = undefined; bodyLoading.value = false }
 function closeDetail() {
  detailRequest?.abort(); resetBody()
  detail.value = undefined; detailLoading.value = false
 }
 async function loadFlows(silent = false) {
  flowRequest?.abort()
  if (!selectedID.value) { flows.value = []; total.value = 0; return }
  const controller = new AbortController(); flowRequest = controller
  if (!silent) loading.value = true
  try {
   const result = await captureApi.flows(selectedID.value, { page: page.value, q: appliedQuery.value, kind: appliedKind.value }, controller.signal)
   if (controller.signal.aborted) return
   flows.value = result.items; total.value = result.total
  } catch (cause) { if (!controller.signal.aborted && !silent) fail(cause) }
  finally { if (flowRequest === controller && !silent) loading.value = false }
 }
 async function silentRefreshDetail() {
  if (!detail.value || !selectedID.value || detailLoading.value) return
  const current = detail.value
  if (current.response_status && !current.error && current.breakpoint?.state !== 'paused') return
  try {
   const updated = await captureApi.detail(selectedID.value, current.id, new AbortController().signal)
   if (!disposed && detail.value?.id === updated.id) detail.value = updated
  } catch { /* keep current snapshot on background detail poll */ }
 }
 async function refresh(initial = false) {
  if (refreshing) return
  refreshing = true
  sessionRequest?.abort()
  const controller = new AbortController(); sessionRequest = controller
  try {
   if (initial || !status.value) {
    const nextStatus = await captureApi.status(controller.signal)
    if (controller.signal.aborted) return
    status.value = nextStatus
    if (!selectedHost.value) {
     selectedHost.value = nextStatus.recommended_lan_host || nextStatus.lan_hosts?.[0]?.ip || ''
    }
   }
   const result = await captureApi.sessions(controller.signal)
   if (controller.signal.aborted) return
   sessions.value = result.items
   if(selectedID.value && !result.items.some(item=>item.id===selectedID.value)){closeDetail();selectedID.value='';flows.value=[];total.value=0}
   if (!selectedID.value && result.items[0]) selectedID.value = result.items[0].id
   error.value = ''
   if (initial || !paused.value) {
    await loadFlows(!initial)
    if (!initial) void silentRefreshDetail()
   }
  } catch (cause) { if (!controller.signal.aborted) fail(cause) }
  finally { refreshing = false }
 }
 async function act(action: () => Promise<unknown>) {
  if (disposed || busy.value) return false
  busy.value = true
  try { await action(); if (!disposed) await refresh(); return true } catch (cause) { fail(cause); return false }
  finally { busy.value = false }
 }
 function create(input: { name: string; device_ip: string; kind: string }) {
  return act(async () => {
   const session = await captureApi.create(input)
   if (disposed) return
   selectedID.value = session.id; page.value = 1
  })
 }
 async function openDetail(flow: CaptureFlow) {
  closeDetail()
  const controller = new AbortController(); detailRequest = controller; detailLoading.value = true
  try {
   const result = await captureApi.detail(selectedID.value, flow.id, controller.signal)
   if (!controller.signal.aborted) detail.value = result
  } catch (cause) { if (!controller.signal.aborted) fail(cause) }
  finally { if (detailRequest === controller) detailLoading.value = false }
 }
 async function loadBody(side: 'request' | 'response' | 'message', index?: number) {
  bodyRequest?.abort(); preview.value = undefined
  if (!detail.value) return
  const controller = new AbortController(); bodyRequest = controller; bodyLoading.value = true
  try {
   const result = await captureApi.body(selectedID.value, detail.value.id, side, controller.signal, index)
   if (!controller.signal.aborted) preview.value = result
  } catch (cause) { if (!controller.signal.aborted) fail(cause) }
  finally { if (bodyRequest === controller) bodyLoading.value = false }
 }
 function search() { appliedQuery.value = query.value.trim(); appliedKind.value = kind.value; page.value = 1; closeDetail(); return loadFlows() }
 function select(id: string) { selectedID.value = id }
 watch(selectedID, () => { page.value = 1; closeDetail(); flows.value = []; void loadFlows() })
 onMounted(() => {
  void refresh(true)
  timer = setInterval(() => {
   if (!document.hidden && !busy.value && !paused.value && !refreshing && !loading.value) void refresh()
  }, 3000)
 })
 onBeforeUnmount(() => {
  disposed = true; clearInterval(timer); sessionRequest?.abort(); flowRequest?.abort(); closeDetail()
 })
  return { status, sessions, selected, selectedID, selectedHost, flows, total, page, query, kind, paused, busy, loading, error,
   detail, preview, detailLoading, bodyLoading, refresh, loadFlows, search, select, create, openDetail, closeDetail, loadBody, resetBody,
  loadMessage: (index: number) => loadBody('message', index),
  clone: () => act(async () => { const value = await captureApi.clone(selectedID.value); if (!disposed) selectedID.value = value.id }),
  replay: () => detail.value ? act(() => captureApi.control(selectedID.value,'request.replay',{flow_id:detail.value!.id})) : Promise.resolve(false),
  start: () => selected.value && !captureIsActive(selected.value) ? act(() => captureApi.start(selectedID.value)) : Promise.resolve(),
  restart: () => selected.value && ['stopped', 'failed', 'interrupted'].includes(selected.value.state) ? act(() => captureApi.restart(selectedID.value)) : Promise.resolve(),
  remove: (id: string) => act(async () => {
   await captureApi.remove(id)
   if (!disposed && selectedID.value === id) {
    closeDetail()
    selectedID.value = ''
    flows.value = []
    total.value = 0
   }
  }),
  stop: () => selected.value && captureIsActive(selected.value) ? act(() => captureApi.stop(selectedID.value)) : Promise.resolve()
 }
}
