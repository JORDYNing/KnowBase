import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import test from 'node:test'
import ts from 'typescript'
import { compileScript, parse } from '@vue/compiler-sfc'
import * as vue from 'vue'

const source = readFileSync(new URL('./RenameDocumentDialog.vue', import.meta.url), 'utf8')
const { descriptor } = parse(source)
const compiled = ts.transpileModule(compileScript(descriptor, { id: 'rename-test', inlineTemplate: true }).content, {
  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
}).outputText
const translate = (key: string) => key
type Host = { type: string; props: Record<string, any>; children: Host[]; text: string; parent?: Host }
const node = (type: string): Host => ({ type, props: {}, children: [], text: '' })
const renderer = vue.createRenderer<Host, Host>({
  createElement: node,
  createText: text => ({ ...node('#text'), text }),
  createComment: text => ({ ...node('#comment'), text }),
  patchProp: (el, key, _old, value) => { el.props[key] = value },
  setText: (el, text) => { el.text = text },
  setElementText: (el, text) => { el.children = []; el.text = text },
  parentNode: el => el.parent || null,
  nextSibling: el => el.parent?.children[el.parent.children.indexOf(el) + 1] || null,
  insert(el, parent, anchor) {
    if (el.parent) el.parent.children.splice(el.parent.children.indexOf(el), 1)
    el.parent = parent
    const index = anchor ? parent.children.indexOf(anchor) : -1
    parent.children.splice(index < 0 ? parent.children.length : index, 0, el)
  },
  remove(el) {
    el.parent?.children.splice(el.parent.children.indexOf(el), 1)
    el.parent = undefined
  },
})
const textOf = (el: Host): string => el.type === '#comment' ? '' : el.text + el.children.map(textOf).join('')
const all = (el: Host, predicate: (node: Host) => boolean): Host[] => [
  ...(predicate(el) ? [el] : []), ...el.children.flatMap(child => all(child, predicate)),
]


async function fixture({ fail = false, pending = false, canRename = true } = {}) {
  const state = vue.reactive({ visible: false, canRename, item: { id: 'doc', type: 'file', file_name: 'original', original_file_name: 'original.pdf' } })
  const requests: unknown[] = []
  const saved: unknown[] = []
  let resolveRequest: (() => void) | undefined
  const exports: { default?: vue.Component } = {}
  runInNewContext(compiled, { exports, require(name: string) {
    if (name === 'vue') return vue
    if (name === 'vue-i18n') return { useI18n: () => ({ t: translate }) }
    if (name === 'tdesign-vue-next') return { MessagePlugin: { success() {} } }
    if (name === '@/api/knowledge-base') return { renameKnowledgeFile: async (id: string, fileName: string) => {
      requests.push([id, fileName])
      if (pending) await new Promise<void>(resolve => { resolveRequest = resolve })
      if (fail) throw new Error('save failed')
      return { success: true, data: { file_name: fileName, title: fileName } }
    } }
    throw new Error(name)
  } })
  const root = node('root')
  const app = renderer.createApp({ setup: () => () => vue.h(exports.default!, {
    ...state, 'onUpdate:visible': (value: boolean) => { state.visible = value }, onSaved: (value: unknown) => saved.push(JSON.parse(JSON.stringify(value))),
  }) })
  app.component('t-dialog', vue.defineComponent({ props: ['visible'], setup: (props, { attrs, slots }) => () => props.visible ? vue.h('dialog', attrs, slots.default?.()) : null }))
  app.component('t-input', vue.defineComponent({ setup: (_props, { attrs }) => () => vue.h('input', attrs) }))
  app.mount(root)
  const settle = async () => { for (let i=0;i<5;i++) await vue.nextTick() }
  const find = (type: string) => { const el = all(root, node => node.type === type)[0]; assert.ok(el); return el }
  const input = async (value: string) => { find('input').props['onUpdate:modelValue'](value); await settle() }
  state.visible = true; await settle()
  return { state, requests, saved, root, find, input, settle, resolve: () => resolveRequest?.(), close: () => app.unmount() }
}

test('opens with original basename and preserves its extension; cancel makes no request', async t => {
  const f = await fixture(); t.after(f.close)
  assert.equal(f.find('input').props.modelValue, 'original')
  await f.input('draft')
  f.find('dialog').props.onClose(); await f.settle()
  assert.equal(f.state.visible, false)
  assert.equal(f.requests.length, 0)
})

test('validates blank, path, control, dot and overlong names before submitting', async t => {
  const f = await fixture(); t.after(f.close)
  for (const value of ['   ', 'a/b.pdf', 'a\\b.pdf', 'bad\u0001.pdf', '.', '..', '文'.repeat(256)]) {
    await f.input(value)
    await f.find('dialog').props.onConfirm(); await f.settle()
    assert.equal(f.requests.length, 0)
    assert.ok(all(f.root, el => el.props.role === 'alert').length)
  }
})

test('trims names, saves selected file and closes after success', async t => {
  const f = await fixture(); t.after(f.close)
  await f.input('  新名称  ')
  await f.find('dialog').props.onConfirm(); await f.settle()
  assert.deepEqual(f.requests, [['doc', '新名称.pdf']])
  assert.deepEqual(f.saved, [{ id: 'doc', file_name: '新名称.pdf', title: '新名称.pdf' }])
  assert.equal(f.state.visible, false)
})

test('save failure retains entered name and dialog for retry', async t => {
  const f = await fixture({ fail: true }); t.after(f.close)
  await f.input('retry')
  await f.find('dialog').props.onConfirm(); await f.settle()
  assert.equal(f.state.visible, true)
  assert.equal(f.find('input').props.modelValue, 'retry')
  assert.equal(f.saved.length, 0)
  assert.match(textOf(f.root), /save failed/)
})

test('in-flight save blocks duplicate submits and cancellation', async t => {
  const f = await fixture({ pending: true }); t.after(f.close)
  const first = f.find('dialog').props.onConfirm(); await f.settle()
  await f.find('dialog').props.onConfirm()
  f.find('dialog').props.onClose(); await f.settle()
  assert.equal(f.requests.length, 1)
  assert.equal(f.state.visible, true)
  assert.equal(f.find('dialog').props['confirm-btn'].loading, true)
  f.resolve(); await first; await f.settle()
  assert.equal(f.state.visible, false)
})

test('read-only or non-file documents cannot submit', async t => {
  const f = await fixture({ canRename: false }); t.after(f.close)
  await f.find('dialog').props.onConfirm()
  f.state.canRename = true; f.state.item.type = 'manual'; await f.settle()
  await f.find('dialog').props.onConfirm()
  assert.equal(f.requests.length, 0)
})

test('file type suffix is preserved and cannot be introduced for extensionless files', async t => {
  const f = await fixture(); t.after(f.close)
  await f.input('new.txt')
  await f.find('dialog').props.onConfirm(); await f.settle()
  assert.deepEqual(f.requests, [['doc', 'new.txt.pdf']])
  f.state.item.original_file_name = 'README'; f.state.visible = true; await f.settle()
  await f.input('README.txt')
  await f.find('dialog').props.onConfirm(); await f.settle()
  assert.equal(f.requests.length, 1)
  assert.match(textOf(f.root), /renameTypeUnchanged/)
})

test('rename menu is available only for writable file entries and emits its action', async t => {
  const menuSource = readFileSync(new URL('./DocumentActionMenu.vue', import.meta.url), 'utf8')
  const { descriptor: menuDescriptor } = parse(menuSource)
  const menuCode = ts.transpileModule(compileScript(menuDescriptor, { id: 'rename-menu-test', inlineTemplate: true }).content, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText
  const exports: { default?: vue.Component } = {}
  runInNewContext(menuCode, { exports, require: (name: string) => { assert.equal(name, 'vue'); return vue } })
  const state = vue.reactive({ type: 'file', canMutateKnowledge: false })
  let renames = 0
  const root = node('root')
  const app = renderer.createApp({ setup: () => () => vue.h(exports.default!, {
    item: { id: 'doc', type: state.type }, canDownload: false, traceVisible: false,
    canMutateKnowledge: state.canMutateKnowledge, onRename: () => { renames++ },
  }) })
  app.config.globalProperties.$t = translate as typeof app.config.globalProperties.$t
  app.component('t-icon', vue.defineComponent({ setup: () => () => null }))
  app.component('t-popconfirm', vue.defineComponent({ setup: (_, { slots }) => () => vue.h('div', {}, slots.default?.()) }))
  app.mount(root); t.after(() => app.unmount())
  const renameButtons = () => all(root, el => el.type === 'button' && textOf(el) === 'knowledgeBase.renameDocument')
  assert.equal(renameButtons().length, 0)
  state.canMutateKnowledge = true; await vue.nextTick()
  assert.equal(renameButtons().length, 1)
  renameButtons()[0]!.props.onClick({ stopPropagation() {} }); assert.equal(renames, 1)
  state.type = 'manual'; await vue.nextTick()
  assert.equal(renameButtons().length, 0)
})

test('file type hint is translated in the document namespace in every locale', async () => {
  for (const locale of ['zh-CN', 'zh-TW', 'en-US', 'ja-JP', 'ko-KR', 'ru-RU']) {
    const { default: messages } = await import(`../../../i18n/locales/${locale}.ts`)
    assert.equal(typeof messages.knowledgeBase.renameTypeUnchanged, 'string', locale)
    assert.ok(messages.knowledgeBase.renameTypeUnchanged.length > 0, locale)
  }
})
