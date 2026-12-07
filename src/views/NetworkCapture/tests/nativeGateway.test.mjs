import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createRenderer, h, shallowRef } from 'vue'
import ts from 'typescript'
const requests = [], popups = []
const key = Symbol.for('testcenter.capture.native.gateway.test')
globalThis[key] = { openNative: (id, signal) => new Promise((resolve, reject) => requests.push({ id, signal, resolve, reject })) }
const dataURL = value => 'data:text/javascript;base64,' + Buffer.from(value).toString('base64')
const api = dataURL("export const captureApi=globalThis[Symbol.for('testcenter.capture.native.gateway.test')]")
const urls = dataURL("export const buildCaptureNativeUrl=port=>{if(port<19080||port>=20080)throw new Error('invalid port');return 'http://platform.example.test:'+port}")
const code = ts.transpileModule(readFileSync(new URL('../composables/useCaptureNativeGateway.ts', import.meta.url), 'utf8'), { compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.ESNext } }).outputText
 .replace(/from ['"]vue['"]/g, `from '${import.meta.resolve('vue')}'`).replace(/from ['"]@\/api\/networkCapture['"]/g, `from '${api}'`).replace(/from ['"]@\/utils\/runtimeUrl['"]/g, `from '${urls}'`)
const { useCaptureNativeGateway } = await import(dataURL(code))
const renderer = createRenderer({ createElement: () => ({}), createText: () => ({}), createComment: () => ({}), insert() {}, remove() {}, setText() {}, setElementText() {}, patchProp() {}, parentNode() { return null }, nextSibling() { return null } })
function popup() {
 const result = { closed: false, location: { href: 'about:blank' }, opener: {}, submitted: [], close() { this.closed = true } }
 result.document = { title: '', body: { textContent: '', replaceChildren() {} }, createElement(tag) { return tag === 'form' ? { children: [], append(item) { this.children.push(item) }, submit() { result.submitted.push(this); result.location.href = this.action } } : {} } }
 popups.push(result); return result
}
function mount() {
 requests.length = 0; popups.length = 0; globalThis.window = { open: popup }
 const context = shallowRef({ sessionID: 'one', ready: true, active: true }); let api
 const app = renderer.createApp({ setup() { api = useCaptureNativeGateway(() => context.value); return () => h('div') } }); app.mount({})
 return { api, context, close: () => { app.unmount(); delete globalThis.window } }
}
test('opens only on click and posts one-use ticket in body with opener detached', async () => {
 const view = mount()
 try {
  assert.equal(popups.length, 0); const pending = view.api.open(); assert.equal(popups[0].opener, null)
  requests[0].resolve({ port: 19080, ticket: 'ephemeral-fixture' }); await pending
  const form = popups[0].submitted[0]
  assert.equal(form.method, 'POST'); assert.equal(form.action, 'http://platform.example.test:19080/bootstrap')
  assert.equal(form.children[0].value, 'ephemeral-fixture'); assert.equal(form.action.includes('ephemeral-fixture'), false)
 } finally { view.close() }
 assert.equal(popups[0].closed, false)
})
test('session switch and unmount cancel pending window without opening another session', async () => {
 const view = mount(); const pending = view.api.open(); view.context.value = { ...view.context.value, sessionID: 'two' }
 requests[0].resolve({ port: 19080, ticket: 'stale' }); await pending
 assert.equal(requests[0].signal.aborted, true); assert.equal(popups[0].closed, true); assert.equal(popups[0].submitted.length, 0)
 const another = view.api.open(); view.close(); requests[1].resolve({ port: 19081, ticket: 'late' }); await another
 assert.equal(popups[1].closed, true); assert.equal(popups[1].submitted.length, 0)
})
test('popup blocking and API failures are visible, unavailable context has no side effect', async () => {
 const view = mount()
 try {
  view.context.value = { ...view.context.value, active: false }; await view.api.open(); assert.equal(popups.length, 0)
  view.context.value = { ...view.context.value, active: true }; window.open = () => null; await view.api.open(); assert.match(view.api.error.value, /阻止/); assert.equal(requests.length, 0)
  window.open = popup; const pending = view.api.open(); requests[0].reject(new Error('worker stopped')); await pending
  assert.equal(view.api.error.value, 'worker stopped'); assert.equal(popups[0].closed, true)
 } finally { view.close() }
})
