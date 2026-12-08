import assert from 'node:assert/strict'
import test from 'node:test'
import { isDefaultModelForType, selectInitialModelId } from './modelDefaults'

test('creation picks independent vision, chat and ASR defaults', () => {
  const models = [
    { id: 'chat', type: 'KnowledgeQA', is_default: true, parameters: { supports_vision: true } },
    { id: 'vision', type: 'KnowledgeQA', default_for: ['VLLM'], parameters: { supports_vision: true } },
    { id: 'asr-first', type: 'ASR' },
    { id: 'asr-default', type: 'ASR', is_default: true },
  ]
  assert.equal(selectInitialModelId(models, 'KnowledgeQA'), 'chat')
  assert.equal(selectInitialModelId(models, 'VLLM'), 'vision')
  assert.equal(selectInitialModelId(models, 'ASR'), 'asr-default')
  assert.equal(isDefaultModelForType(models[0], 'VLLM'), false)
  assert.equal(isDefaultModelForType(models[1], 'VLLM'), true)
  assert.equal(isDefaultModelForType(models[1], 'KnowledgeQA'), false)
})

test('vision fallback prefers a native default and skips unavailable models', () => {
  const models = [
    { id: 'chat', type: 'KnowledgeQA', is_default: true, parameters: { supports_vision: true } },
    { id: 'inactive', type: 'VLLM', default_for: ['VLLM'], status: 'downloading' },
    { id: 'native', type: 'VLLM', is_default: true },
  ]
  assert.equal(selectInitialModelId(models, 'VLLM'), 'native')
  assert.equal(selectInitialModelId(models.slice(0, 2), 'VLLM'), 'chat')
  assert.equal(selectInitialModelId(models, 'ASR'), null)
})

test('new configurations never pick an unavailable default model', () => {
  assert.equal(selectInitialModelId([
    { id: 'retired', type: 'KnowledgeQA', available: false, is_default: true },
    { id: 'replacement', type: 'KnowledgeQA', available: true },
    { id: 'other-type', type: 'Embedding', is_default: true },
  ], 'KnowledgeQA'), 'replacement')
})

test('older responses without availability stay compatible and unavailable-only lists have no default', () => {
  assert.equal(selectInitialModelId([{ id: 'legacy', type: 'KnowledgeQA' }], 'KnowledgeQA'), 'legacy')
  assert.equal(selectInitialModelId([{ id: 'retired', type: 'KnowledgeQA', available: false }], 'KnowledgeQA'), null)
})
