import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'

const source = readFileSync(new URL('./index.ts', import.meta.url), 'utf8')
const compiled = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.CommonJS } }).outputText

test('model lists preserve unavailable records and their bindings while still supporting type filtering', async () => {
  const models = [
    { id: 'retired', name: 'Retired', type: 'KnowledgeQA', available: false, unavailable_reason: 'Unavailable' },
    { id: 'chat', name: 'Chat', type: 'KnowledgeQA', available: true },
    { id: 'embedding', name: 'Embedding', type: 'Embedding' },
  ]
  const exports: any = {}
  runInNewContext(compiled, {
    exports, console, Promise,
    require: (name: string) => {
      if (name === '../../utils/request') return { get: async () => ({ success: true, data: [...models] }) }
      if (name === '@/i18n') return { default: { global: { t: (key: string) => key } } }
      return {}
    },
  })
  const all = await exports.listModels()
  assert.deepEqual(Array.from(all, (model: any) => model.id), ['retired', 'chat', 'embedding'])
  assert.equal(all[0].available, false)
  assert.equal(all[0].unavailable_reason, 'Unavailable')
  const chat = await exports.listModels('KnowledgeQA')
  assert.deepEqual(Array.from(chat, (model: any) => model.id), ['retired', 'chat'])
})
