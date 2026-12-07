import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { parse, compileScript } from '@vue/compiler-sfc'
import ts from 'typescript'
import { createRenderer, defineComponent, h, nextTick } from 'vue'

// Compile the actual local components without adding a test dependency or
// publishing a route. This renderer verifies behavior, not browser CSS/focus.
const modules = new Map()
function moduleURL(url) {
  if (modules.has(url.href)) return modules.get(url.href)
  let source = readFileSync(url, 'utf8')
  if (url.pathname.endsWith('.vue')) {
    const { descriptor, errors } = parse(source)
    assert.equal(errors.length, 0)
    source = compileScript(descriptor, {
      id: url.pathname, inlineTemplate: true,
      templateOptions: { compilerOptions: { hoistStatic: false } }
    }).content
  }
  let code = ts.transpileModule(source, {
    compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.ESNext }
  }).outputText
  code = code.replace(/from (['"])([^'"]+)\1/g, (_match, _quote, name) => {
    const target = name.startsWith('.')
      ? moduleURL(new URL(name.endsWith('.vue') || name.endsWith('.ts') ? name : name + '.ts', url))
      : import.meta.resolve(name)
    return `from '${target}'`
  })
  const result = 'data:text/javascript;base64,' + Buffer.from(code).toString('base64')
  modules.set(url.href, result)
  return result
}
const Workbench = (await import(moduleURL(new URL('../components/CaptureWorkbench.vue', import.meta.url)))).default
const CapabilityTable = (await import(moduleURL(new URL('../components/CaptureCapabilityTable.vue', import.meta.url)))).default

function node(type, text = '') { return { type, text, props: {}, children: [], parent: null } }
const renderer = createRenderer({
  createElement: type => node(type), createText: text => node('#text', text), createComment: text => node('#comment', text),
  setText: (el, text) => { el.text = text },
  setElementText: (el, text) => { el.text = text; el.children = [] },
  patchProp: (el, key, _previous, value) => { el.props[key] = value },
  insert(el, parent, anchor = null) {
    if (el.parent) el.parent.children.splice(el.parent.children.indexOf(el), 1)
    el.parent = parent
    const index = anchor ? parent.children.indexOf(anchor) : -1
    parent.children.splice(index < 0 ? parent.children.length : index, 0, el)
  },
  remove(el) { if (el.parent) el.parent.children.splice(el.parent.children.indexOf(el), 1); el.parent = null },
  parentNode: el => el.parent,
  nextSibling: el => el.parent?.children[el.parent.children.indexOf(el) + 1] || null
})
const Wrapper = defineComponent({ setup: (_, { slots }) => () => h('span', {}, slots.default?.()) })
function text(el) { return (el.type === '#comment' ? '' : el.text) + el.children.map(text).join('') }
function findAll(el, predicate) { return [...(predicate(el) ? [el] : []), ...el.children.flatMap(child => findAll(child, predicate))] }
function mount(component = Workbench, props = {}) {
  const root = node('root')
  const app = renderer.createApp({ setup: () => () => h(component, props) })
  app.component('el-icon', Wrapper); app.component('el-tag', Wrapper)
  app.mount(root)
  return { root, unmount: () => app.unmount() }
}

test('baseline makes its unconnected state clear without an executable action', () => {
  const view = mount()
  try {
    assert.match(text(view.root), /网络抓包/)
    assert.match(text(view.root), /尚未连接运行时/)
    assert.match(text(view.root), /尚未启用流量采集/)
    assert.equal(findAll(view.root, el => el.type === 'button').length, 4)
    assert.equal(findAll(view.root, el => el.type === 'tr').length, 8)
    assert.equal(findAll(view.root, el => el.type === 'iframe').length, 0)
  } finally { view.unmount() }
})

test('category buttons filter rendered capabilities and expose selection', async () => {
  const view = mount()
  try {
    for (const [label, count, expected] of [['调试与规则', 2, '原生专家视图'], ['体验增强', 2, 'AES 解码与环境变量'], ['采集与连接', 3, '移动设备连接'], ['全部能力', 7, '多协议流量']]) {
      const button = findAll(view.root, el => el.type === 'button' && text(el) === label)[0]
      assert.ok(button)
      button.props.onClick(); await nextTick()
      assert.equal(button.props['aria-pressed'], true)
      assert.equal(findAll(view.root, el => el.type === 'tr').length, count + 1)
      assert.match(text(view.root), new RegExp(expected))
      assert.equal(findAll(view.root, el => el.type === 'button' && el.props['aria-pressed'] === true).length, 1)
    }
  } finally { view.unmount() }
})

test('empty capabilities have an explicit state and a named scroll region', () => {
  const view = mount(CapabilityTable, { capabilities: [] })
  try {
    assert.match(text(view.root), /当前分类暂无能力条目/)
    const region = findAll(view.root, el => el.props.role === 'region')[0]
    assert.ok(region.props['aria-label'])
    assert.equal(region.props.tabindex, '0')
  } finally { view.unmount() }
})
