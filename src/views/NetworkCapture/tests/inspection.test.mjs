import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createRenderer, h, shallowRef } from 'vue'
import ts from 'typescript'

// Test the composable's public load/state contract with deliberately late replies.
// A custom renderer gives lifecycle cleanup without installing another test stack.
const requests = []
const fixtureKey = Symbol.for('testcenter.capture.inspection.test')
globalThis[fixtureKey] = { inspect: (id, flow, signal) => new Promise((resolve, reject) => requests.push({ id, flow, signal, resolve, reject })) }
const stub = 'data:text/javascript;base64,' + Buffer.from("export const captureApi = globalThis[Symbol.for('testcenter.capture.inspection.test')]").toString('base64')
const source = readFileSync(new URL('../composables/useCaptureInspection.ts', import.meta.url), 'utf8')
const code = ts.transpileModule(source, { compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.ESNext } }).outputText
 .replace(/from ['"]vue['"]/g, `from '${import.meta.resolve('vue')}'`)
 .replace(/from ['"]@\/api\/networkCapture['"]/g, `from '${stub}'`)
const { useCaptureInspection } = await import('data:text/javascript;base64,' + Buffer.from(code).toString('base64'))
const renderer = createRenderer({
 createElement: () => ({}), createText: () => ({}), createComment: () => ({}),
 insert() {}, remove() {}, setText() {}, setElementText() {}, patchProp() {}, parentNode() { return null }, nextSibling() { return null }
})
function mount() {
 const context = shallowRef({ sessionID: 'one', flowID: '', ready: true, active: true, open: true })
 let api
 const app = renderer.createApp({ setup() { api = useCaptureInspection(() => context.value); return () => h('div') } })
 app.mount({})
 return { api, context, close: () => app.unmount() }
}
test('inspection is on-demand and session change discards late results', async () => {
 requests.length = 0
 const view = mount()
 try {
  assert.equal(requests.length, 0)
  const first = view.api.load()
  assert.equal(view.api.busy.value, true)
  view.context.value = { ...view.context.value, sessionID: 'two' }
  assert.equal(requests[0].signal.aborted, true)
  const second = view.api.load()
  requests[1].resolve({ version: 'second' }); await second
  requests[0].resolve({ version: 'stale' }); await first
  assert.equal(view.api.data.value.version, 'second')
  assert.equal(view.api.busy.value, false)
 } finally { view.close() }
})
test('close, stop and unmount abort reads and prevent stale errors or further work', async () => {
 requests.length = 0
 const view = mount()
 const pending = view.api.load()
 view.context.value = { ...view.context.value, open: false }
 requests[0].reject(new Error('late failure')); await pending
 assert.equal(view.api.error.value, '')
 await view.api.load(); assert.equal(requests.length, 1)
 view.context.value = { ...view.context.value, open: true, active: false }
 await view.api.load(); assert.equal(requests.length, 1)
 view.context.value = { ...view.context.value, active: true, ready: false }
 await view.api.load(); assert.equal(requests.length, 1)
 view.context.value = { ...view.context.value, ready: true }
 const last = view.api.load(); view.close()
 assert.equal(requests[1].signal.aborted, true)
 requests[1].resolve({ version: 'late unmount' }); await last
 assert.equal(view.api.data.value, undefined)
 await view.api.load(); assert.equal(requests.length, 2)
})
test('an active inspection failure is visible and explicit retry can recover', async () => {
 requests.length = 0
 const view = mount()
 try {
  const first = view.api.load(); requests[0].reject(new Error('worker stopped')); await first
  assert.equal(view.api.error.value, 'worker stopped')
  const second = view.api.load(); requests[1].resolve({ version: 'recovered' }); await second
  assert.equal(view.api.error.value, '')
  assert.equal(view.api.data.value.version, 'recovered')
 } finally { view.close() }
})
