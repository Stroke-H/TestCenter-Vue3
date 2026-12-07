import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { parse, compileScript } from '@vue/compiler-sfc'
import ts from 'typescript'
import { createRenderer, defineComponent, h, nextTick, reactive } from 'vue'

const queue = []
globalThis[Symbol.for('testcenter.capture.mobile-certificate.test')] = {
 mobileGuide: (id, signal) => new Promise((resolve, reject) => queue.push({ id, signal, resolve, reject }))
}
const encode = source => 'data:text/javascript;base64,' + Buffer.from(source).toString('base64')
const api = encode("export const captureApi = globalThis[Symbol.for('testcenter.capture.mobile-certificate.test')]")
function moduleURL(url) {
 const { descriptor, errors } = parse(readFileSync(url, 'utf8'))
 assert.equal(errors.length, 0)
 let code = ts.transpileModule(compileScript(descriptor, { id: url.pathname, inlineTemplate: true, templateOptions: { compilerOptions: { hoistStatic: false } } }).content, { compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.ESNext } }).outputText
 code = code.replace(/from (['"])([^'"]+)\1/g, (_match, _quote, name) => `from '${name === '@/api/networkCapture' ? api : name.startsWith('.') ? moduleURL(new URL(name, url)) : import.meta.resolve(name)}'`)
 return encode(code)
}
const Guide = (await import(moduleURL(new URL('../components/CaptureMobileGuide.vue', import.meta.url)))).default
const node = (type, text = '') => ({ type, text, props: {}, children: [], parent: null })
const renderer = createRenderer({
 createElement: type => node(type), createText: text => node('#text', text), createComment: text => node('#comment', text),
 setText: (el, text) => { el.text = text }, setElementText: (el, text) => { el.text = text; el.children = [] },
 patchProp: (el, key, _old, value) => { el.props[key] = value },
 insert(el, parent, anchor = null) { if (el.parent) el.parent.children.splice(el.parent.children.indexOf(el), 1); el.parent = parent; const index = anchor ? parent.children.indexOf(anchor) : -1; parent.children.splice(index < 0 ? parent.children.length : index, 0, el) },
 remove(el) { if (el.parent) el.parent.children.splice(el.parent.children.indexOf(el), 1); el.parent = null },
 parentNode: el => el.parent, nextSibling: el => el.parent?.children[el.parent.children.indexOf(el) + 1] || null
})
const Wrapper = defineComponent({ setup: (_, { slots }) => () => h('div', {}, [slots.default?.(), slots.footer?.()]) })
const Button = defineComponent({ inheritAttrs: false, props: ['disabled', 'loading'], setup: (props, { attrs, slots }) => () => h('button', { ...attrs, disabled: props.disabled }, slots.default?.()) })
const text = el => (el.type === '#comment' ? '' : el.text) + el.children.map(text).join('')
const find = (el, predicate) => [...(predicate(el) ? [el] : []), ...el.children.flatMap(child => find(child, predicate))]
async function flush() { await new Promise(setImmediate); await nextTick() }
function fixture(state = 'running', ready = true) {
 assert.equal(queue.length, 0)
 const props = reactive({ session: { id: 'synthetic-session-a', state, listen_host: '192.168.50.20' }, ready })
 const root = node('root')
 const app = renderer.createApp({ setup: () => () => h(Guide, props) })
 for (const name of ['el-dialog', 'el-tag', 'el-descriptions', 'el-descriptions-item', 'el-alert']) app.component(name, Wrapper)
 app.component('el-button', Button); app.directive('loading', {})
 app.mount(root)
 return { props, root, unmount: () => app.unmount() }
}
function response(label = 'a') {
 return { url: 'http://platform.example.test/network_capture', qr: 'data:image/png;base64,legacy', instructions: 'synthetic instructions', proxy_host: 'platform.example.test', proxy_port: 19001, device_ip: '192.168.50.20', certificate: { url: 'http://platform.example.test/api/certificate-' + label + '.cer', qr: 'data:image/png;base64,synthetic-' + label, subject: 'Synthetic CA ' + label, sha256: 'AB'.repeat(32), not_before: '2026-01-01T00:00:00Z', not_after: '2036-01-01T00:00:00Z' } }
}

test('new draft never starts capture or requests a certificate; running displays direct download and expiry', async () => {
 const view = fixture('draft')
 try {
  assert.equal(queue.length, 0); assert.match(text(view.root), /点击“开始抓包”/); assert.equal(find(view.root, el => el.type === 'img').length, 0)
  view.props.session.state = 'running'; await flush()
  const req = queue.shift(); assert.equal(req.id, 'synthetic-session-a'); req.resolve(response()); await flush()
  const image = find(view.root, el => el.type === 'img')[0]; assert.match(image.props.alt, /直接下载.*无需登录/)
  assert.equal(image.props.src, response().certificate.qr)
  assert.match(text(view.root), /Synthetic CA a/); assert.match(text(view.root), /2036/); assert.match(text(view.root), /北京时间/)
  assert.ok(find(view.root, el => el.type === 'a' && el.props.href === response().certificate.url).length)
  view.props.session.state = 'stopping'; await flush(); assert.equal(find(view.root, el => el.type === 'img').length, 0); assert.match(text(view.root), /下载入口已关闭/)
 } finally { view.unmount() }
})

test('switching sessions aborts previous request and a late response cannot restore its QR', async () => {
 const view = fixture(); const first = queue.shift()
 try {
  view.props.session = { ...view.props.session, id: 'synthetic-session-b' }; await flush()
  const second = queue.shift(); assert.equal(first.signal.aborted, true)
  second.resolve(response('b')); await flush(); first.resolve(response('a')); await flush()
  assert.match(text(view.root), /Synthetic CA b/); assert.doesNotMatch(text(view.root), /Synthetic CA a/)
  assert.equal(find(view.root, el => el.type === 'img')[0].props.src, response('b').certificate.qr)
 } finally { view.unmount() }
})

test('failed reads show retry and never show a stale success QR', async () => {
 const view = fixture()
 try {
  queue.shift().reject(new Error('synthetic unavailable')); await flush()
  assert.match(text(view.root), /synthetic unavailable/); assert.equal(find(view.root, el => el.type === 'img').length, 0)
  const button = find(view.root, el => el.type === 'button' && text(el) === '重试生成二维码')[0]
  const action = button.props.onClick(); const req = queue.shift(); req.resolve(response()); await action; await flush()
  assert.equal(find(view.root, el => el.type === 'img').length, 1); assert.doesNotMatch(text(view.root), /synthetic unavailable/)
 } finally { view.unmount() }
})

test('loopback and old backend do not auto-request or pretend that navigation QR downloads a certificate', async () => {
 const view = fixture('running', false)
 try {
  assert.equal(queue.length, 0); assert.match(text(view.root), /后端尚未加载/); assert.equal(find(view.root, el => el.type === 'img').length, 0)
  view.props.session.listen_host = '127.0.0.1'; await flush()
  assert.equal(queue.length, 0); assert.match(text(view.root), /本机会话不开放/); assert.equal(find(view.root, el => el.type === 'button').length, 0)
 } finally { view.unmount() }
})

test('unmount cancels work and late completion cannot schedule or display anything', async () => {
 const view = fixture(); const req = queue.shift(); view.unmount()
 assert.equal(req.signal.aborted, true); req.resolve(response()); await flush(); assert.equal(queue.length, 0)
})
