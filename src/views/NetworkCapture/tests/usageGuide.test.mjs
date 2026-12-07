import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { parse, compileScript } from '@vue/compiler-sfc'
import ts from 'typescript'
import { createRenderer, defineComponent, h, nextTick, reactive } from 'vue'

const encode = value => 'data:text/javascript;base64,' + Buffer.from(value).toString('base64')
function moduleURL(url) {
 let source = readFileSync(url, 'utf8')
 if (url.pathname.endsWith('.vue')) {
  const { descriptor, errors } = parse(source); assert.equal(errors.length, 0)
  source = compileScript(descriptor, { id: url.pathname, inlineTemplate: true, templateOptions: { compilerOptions: { hoistStatic: false } } }).content
 }
 let code = ts.transpileModule(source, { compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.ESNext } }).outputText
 code = code.replace(/from (['"])([^'"]+)\1/g, (_match, _quote, name) => `from '${name.startsWith('.') ? moduleURL(new URL(name.endsWith('.vue') || name.endsWith('.ts') ? name : name + '.ts', url)) : import.meta.resolve(name)}'`)
 return encode(code)
}
const Guide = (await import(moduleURL(new URL('../components/CaptureUsageGuide.vue', import.meta.url)))).default
const { captureUsageSections } = await import(moduleURL(new URL('../usageGuide.ts', import.meta.url)))
const node = (type, text = '') => ({ type, text, props: {}, children: [], parent: null })
const renderer = createRenderer({
 createElement: type => node(type), createText: text => node('#text', text), createComment: text => node('#comment', text),
 setText: (el, text) => { el.text = text }, setElementText: (el, text) => { el.text = text; el.children = [] },
 patchProp: (el, key, _old, value) => { el.props[key] = value },
 insert(el, parent, anchor = null) { if (el.parent) el.parent.children.splice(el.parent.children.indexOf(el), 1); el.parent = parent; const index = anchor ? parent.children.indexOf(anchor) : -1; parent.children.splice(index < 0 ? parent.children.length : index, 0, el) },
 remove(el) { if (el.parent) el.parent.children.splice(el.parent.children.indexOf(el), 1); el.parent = null },
 parentNode: el => el.parent, nextSibling: el => el.parent?.children[el.parent.children.indexOf(el) + 1] || null
})
const text = el => (el.type === '#comment' ? '' : el.text) + el.children.map(text).join('')
const find = (el, predicate) => [...(predicate(el) ? [el] : []), ...el.children.flatMap(child => find(child, predicate))]
const Wrapper = defineComponent({ setup: (_, { slots }) => () => h('span', {}, slots.default?.()) })
const Button = defineComponent({ inheritAttrs: false, setup: (_, { attrs, slots }) => () => h('button', attrs, slots.default?.()) })
const Dialog = defineComponent({ props: ['modelValue'], setup: (props, { slots }) => () => props.modelValue ? h('section', { role: 'dialog' }, [slots.default?.(), slots.footer?.()]) : null })
function fixture(props = {}) {
 const input = reactive(props), root = node('root')
 const app = renderer.createApp({ setup: () => () => h(Guide, input) })
 app.component('el-button', Button); app.component('el-dialog', Dialog); app.component('el-icon', Wrapper)
 app.mount(root)
 return { root, input, unmount: () => app.unmount() }
}
async function click(view, label) { const button = find(view.root, el => el.type === 'button' && text(el) === label)[0]; assert.ok(button, label); button.props.onClick(); await nextTick(); return button }

test('help is closed by default, opens from the labelled tip and performs no capture action', async () => {
 const view = fixture()
 try {
  assert.equal(text(view.root), '使用说明'); assert.equal(find(view.root, el => el.props.role === 'dialog').length, 0)
  const trigger = await click(view, '使用说明')
  assert.equal(trigger.props['aria-expanded'], true); assert.equal(trigger.props['aria-haspopup'], 'dialog')
  assert.match(text(view.root), /在电脑上创建并启动抓包/)
  assert.equal(find(view.root, el => el.type === 'iframe' || el.type === 'input' || el.type === 'form').length, 0)
 } finally { view.unmount() }
})

test('every chapter renders its complete steps and selection is explicit', async () => {
 const view = fixture()
 try {
  await click(view, '使用说明')
  for (const section of captureUsageSections) {
   const button = await click(view, section.label)
   assert.equal(button.props['aria-pressed'], true)
   assert.equal(find(view.root, el => el.props['aria-pressed'] === true).length, 1)
   assert.equal(find(view.root, el => el.type === 'h3')[0].text, section.title)
   for (const step of section.steps) assert.ok(text(view.root).includes(step.body))
   assert.equal(find(view.root, el => el.type === 'li').length, section.steps.length)
   for (const link of find(view.root, el => el.type === 'a')) { assert.match(link.props.href, /^https:\/\//); assert.equal(link.props.rel, 'noopener noreferrer') }
  }
 } finally { view.unmount() }
})

test('current connection values come only from supplied session and close/reopen resets chapter', async () => {
 const view = fixture({ session: { listen_host: '192.168.50.20', proxy_port: 19001 }, proxyHost: 'platform.example.test' })
 try {
  await click(view, '使用说明'); assert.match(text(view.root), /platform.example.test/); assert.match(text(view.root), /19001/); assert.match(text(view.root), /192.168.50.20/)
  await click(view, 'iPhone / iPad'); assert.match(text(view.root), /证书信任设置/)
  await click(view, '我知道了'); assert.equal(find(view.root, el => el.props.role === 'dialog').length, 0)
  await click(view, '使用说明'); assert.match(text(view.root), /在电脑上创建并启动抓包/)
 } finally { view.unmount() }
})

test('no session or inactive loopback session still offers instructions without fake port or phone target', async () => {
 const view = fixture({ session: { listen_host: '127.0.0.1', proxy_port: 0 } })
 try {
  await click(view, '使用说明'); assert.match(text(view.root), /本机回环地址/); assert.match(text(view.root), /启动后显示/); assert.match(text(view.root), /未指定手机/)
  view.input.session = undefined; await nextTick()
  assert.equal(find(view.root, el => el.props['aria-label'] === '当前会话连接信息').length, 0)
  assert.match(text(view.root), /开始抓包/)
 } finally { view.unmount() }
})

test('separate mounted help panels do not share visibility or selected chapter', async () => {
 const first = fixture(), second = fixture()
 try {
  await click(first, '使用说明'); assert.equal(find(second.root, el => el.props.role === 'dialog').length, 0)
  await click(second, '使用说明'); await click(first, 'Android 手机')
  assert.match(text(first.root), /在 Android 上配置证书/); assert.match(text(second.root), /在电脑上创建并启动抓包/)
  await click(first, '我知道了'); assert.equal(find(second.root, el => el.props.role === 'dialog').length, 1)
 } finally { first.unmount(); second.unmount() }
})

test('guide contents have unique locators, meaningful steps and explicit certificate/safety boundaries', () => {
 assert.equal(new Set(captureUsageSections.map(section => section.id)).size, captureUsageSections.length)
 for (const section of captureUsageSections) { assert.ok(section.title && section.intro && section.steps.length >= 4); assert.equal(new Set(section.steps.map(step => step.title)).size, section.steps.length) }
 const all = JSON.stringify(captureUsageSections)
 for (const phrase of ['不会自动','暂停列表刷新','完全信任','指纹','私钥','恢复原','重复','无法','一小时','仅本机']) assert.ok(all.includes(phrase), phrase)
})
