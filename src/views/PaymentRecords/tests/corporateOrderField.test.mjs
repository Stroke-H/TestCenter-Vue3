import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { setImmediate } from 'node:timers/promises'
import { parse, compileScript } from '@vue/compiler-sfc'
import ts from 'typescript'
import { createRenderer, defineComponent, h, nextTick, reactive } from 'vue'

// Exercise the actual SFC with Vue's renderer and public input/emits contracts.
// No browser layout claims: Element Plus input/form wrappers are minimal stubs.
const key = Symbol.for('testcenter.paymentCorporateOrderLookup')
const source = readFileSync(new URL('../components/PaymentCorporateOrderField.vue', import.meta.url), 'utf8')
const { descriptor } = parse(source)
const compiled = compileScript(descriptor, { id: 'payment-corporate-order-test', inlineTemplate: true })
const js = ts.transpileModule(compiled.content, { compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.ESNext } }).outputText
  .replace(/from (['"])vue\1/g, `from '${import.meta.resolve('vue')}'`)
  .replace(/import \{ getPaymentCorporateOrderSuggestion \} from ['"]@\/api\/paymentRecords['"];?/, `const getPaymentCorporateOrderSuggestion = (...args) => globalThis[Symbol.for('testcenter.paymentCorporateOrderLookup')](...args);`)
const Field = (await import('data:text/javascript;base64,' + Buffer.from(js).toString('base64'))).default

function node(type, text = '') { return { type, text, props: {}, children: [], parent: null } }
const renderer = createRenderer({
  createElement: type => node(type), createText: text => node('#text', text), createComment: text => node('#comment', text),
  setText: (el, text) => { el.text = text },
  setElementText: (el, text) => { el.text = text; el.children = [] },
  patchProp: (el, key, previous, value) => { el.props[key] = value },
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
const Input = defineComponent({
  props: ['modelValue', 'disabled'], emits: ['update:modelValue', 'input', 'clear', 'compositionstart'],
  setup(props, { emit, attrs }) {
    return () => h('input', { ...attrs, value: props.modelValue, disabled: props.disabled,
      onInput(event) { emit('update:modelValue', event.target.value); emit('input', event.target.value) },
      onCompositionstart() { emit('compositionstart') }
    })
  }
})
const FormItem = defineComponent({ setup: (_, { slots }) => () => h('label', {}, slots.default?.()) })
function find(el, type) { if (el.type === type) return el; for (const child of el.children) { const found = find(child, type); if (found) return found } }
function text(el) { return (el.type === '#comment' ? '' : el.text) + el.children.map(text).join('') }
async function flush() { await setImmediate(); await nextTick() }
async function mount(overrides = {}) {
  const requests = []
  globalThis[key] = (paymentTime, signal) => new Promise((resolve, reject) => requests.push({ paymentTime, signal, resolve, reject }))
  const state = reactive({ visible: true, editing: false, paymentTime: '2026-12-25 10:00:00', disabled: false, modelValue: '', ...overrides })
  let loading = false
  const root = node('root')
  const app = renderer.createApp({ setup: () => () => h(Field, { ...state, 'onUpdate:modelValue': value => { state.modelValue = value }, onLoadingChange: value => { loading = value } }) })
  app.component('el-input', Input); app.component('el-form-item', FormItem)
  app.mount(root); await flush()
  return { state, requests, root, loading: () => loading, unmount: () => app.unmount(), input: () => find(root, 'input') }
}
const response = value => ({ corporate_order_no: value, period_label: '2026-12-01 ～ 2026-12-25' })

test('suggestion fills the public model and announces its period', async () => {
  const view = await mount()
  try {
    assert.equal(view.loading(), true)
    view.requests[0].resolve(response('001-demo')); await flush()
    assert.equal(view.state.modelValue, '001-demo')
    assert.equal(view.input().props.value, '001-demo')
    assert.equal(view.loading(), false)
    assert.match(text(view.root), /已带入同一周期/)
    assert.match(text(view.root), /2026-12-25/)
  } finally { view.unmount() }
})

test('date changes discard prior suggestions and late responses', async () => {
  const view = await mount()
  try {
    view.state.paymentTime = '2026-12-26 00:00:00'; await flush()
    assert.equal(view.requests[0].signal.aborted, true)
    view.requests[1].resolve({ corporate_order_no: '', period_label: '2026-12-26 ～ 2026-12-31' }); await flush()
    view.requests[0].resolve(response('stale')); await flush()
    assert.equal(view.state.modelValue, '')
    assert.match(text(view.root), /本周期暂无/)
  } finally { view.unmount() }
})

test('manual entry and clear win over delayed lookup; reopening resets the choice', async () => {
  const view = await mount()
  try {
    view.input().props.onInput({ target: { value: 'manual-001' } }); await flush()
    assert.equal(view.loading(), false)
    view.requests[0].resolve(response('stale')); await flush()
    assert.equal(view.state.modelValue, 'manual-001')
    view.input().props.onInput({ target: { value: '' } }); await flush()
    view.state.paymentTime = '2026-12-25 11:00:00'; await flush()
    assert.equal(view.requests.length, 1)
    assert.equal(view.state.modelValue, '')
    view.state.visible = false; await flush()
    view.state.visible = true; await flush()
    assert.equal(view.requests.length, 2)
    view.requests[1].resolve(response('new-period-choice')); await flush()
    assert.equal(view.state.modelValue, 'new-period-choice')
  } finally { view.unmount() }
})

test('editing preserves the saved number without lookup', async () => {
  const view = await mount({ editing: true, modelValue: 'saved-001' })
  try {
    assert.equal(view.requests.length, 0)
    assert.equal(view.input().props.value, 'saved-001')
    assert.match(text(view.root), /修改只影响本条/)
  } finally { view.unmount() }
})

test('lookup failure stays optional and offers a manual path', async () => {
  const view = await mount()
  try {
    view.requests[0].reject(new Error('synthetic offline')); await flush()
    assert.equal(view.loading(), false)
    assert.equal(view.state.modelValue, '')
    assert.match(text(view.root), /自动带入暂不可用/)
    view.input().props.onInput({ target: { value: 'manual' } }); await flush()
    assert.equal(view.state.modelValue, 'manual')
  } finally { view.unmount() }
})

test('IME composition and dialog closure cancel automatic replacement', async () => {
  const view = await mount()
  try {
    view.input().props.onCompositionstart(); await flush()
    assert.equal(view.requests[0].signal.aborted, true)
    view.requests[0].resolve(response('stale')); await flush()
    assert.equal(view.state.modelValue, '')
    view.state.visible = false; await flush()
    view.state.visible = true; await flush()
    view.state.visible = false; await flush()
    view.requests[1].resolve(response('closed')); await flush()
    assert.equal(view.state.modelValue, '')
    assert.equal(view.loading(), false)
  } finally { view.unmount() }
})
