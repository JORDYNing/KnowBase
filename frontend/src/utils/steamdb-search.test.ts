import assert from 'node:assert/strict'
import test from 'node:test'
import { readFileSync } from 'node:fs'
import { buildWebSearchReferences, isWebSearchResultTool, steamdbSearchUnavailableReason } from './agentWebSearch.ts'
import { buildReferenceList } from './referenceSources.ts'
import { getAgentToolIconName } from './agent-tool-icons.ts'
import { evaluateToolRequirement, toolsConsumeFiles } from './tool-capabilities.ts'
import type { WebSearchProviderEntity } from '../api/web-search-provider.ts'

const providers = [{ id: 'explicit', is_default: false }, { id: 'default', is_default: true }] as WebSearchProviderEntity[]

test('SteamDB requires enabled web search and a resolvable provider while preserving selection', () => {
  const config = { allowed_tools: ['steamdb_search'], web_search_enabled: false, web_search_provider_id: 'explicit' }
  assert.equal(steamdbSearchUnavailableReason(config, providers), 'steamdbSearch.requiresWebSearch')
  config.web_search_enabled = true
  assert.equal(steamdbSearchUnavailableReason(config, []), 'steamdbSearch.requiresProvider')
  assert.equal(steamdbSearchUnavailableReason(config, providers), undefined)
  assert.deepEqual(config.allowed_tools, ['steamdb_search'])
  assert.equal(steamdbSearchUnavailableReason({ web_search_enabled: true }, providers), undefined)
  assert.equal(steamdbSearchUnavailableReason({ web_search_enabled: true }, providers.slice(0, 1)), 'steamdbSearch.requiresProvider')
  assert.equal(steamdbSearchUnavailableReason({ web_search_enabled: true, web_search_provider_id: 'missing' }, providers), 'steamdbSearch.requiresProvider')
})

test('SteamDB shares stream/history result handling with no KB or file requirement', () => {
  assert.equal(isWebSearchResultTool('steamdb_search'), true)
  assert.equal(getAgentToolIconName('steamdb_search'), 'internet')
  assert.equal(evaluateToolRequirement('steamdb_search', { vector: false, keyword: false, wiki: false, graph: false, faq: false }, false).ok, true)
  assert.equal(toolsConsumeFiles(['steamdb_search']), false)
})

test('SteamDB references retain differing snippet and long content including tail metrics', () => {
  const content = 'Price $19.99; ' + 'Game details. '.repeat(3000) + 'Current players: 12,345; 24-hour peak: 23,456; all-time peak: 34,567'
  const rows = [{ result_index: 1, title: 'Example Game', url: 'https://steamdb.info/app/123/', snippet: '95% positive; developer Example Studio', content, source: 'SteamDB', published_at: '2026-11-12T00:00:00Z', age: 'today', full_output_path: 'web://saved-results' }]
  const refs = buildWebSearchReferences(rows)
  assert.equal(refs[0].content, rows[0].snippet + '\n\n' + content)
  assert.equal(refs[0].metadata?.source, 'SteamDB')
  assert.equal(refs[0].metadata?.age, 'today')
  assert.equal(refs[0].metadata?.full_output_path, 'web://saved-results')
  for (const references of [refs, JSON.parse(JSON.stringify(refs))]) {
    const [item] = buildReferenceList(references)
    assert.equal(item.kind, 'web')
    assert.equal(item.url, rows[0].url)
    assert.equal(item.snippet, rows[0].snippet)
    assert.equal(item.publishedAt, rows[0].published_at)
    assert.equal(item.content, rows[0].snippet + '\n\n' + content)
    assert.ok(item.content.endsWith('all-time peak: 34,567'))
  }
  assert.equal(rows[0].content, content)
})

test('content-only and identical evidence fields are retained without duplication', () => {
  const base = { result_index: 1, title: 'Game', url: 'https://steamdb.info/app/123/' }
  assert.equal(buildWebSearchReferences([{ ...base, content: 'Players: 12' }])[0].content, 'Players: 12')
  assert.equal(buildWebSearchReferences([{ ...base, snippet: 'Players: 12', content: 'Players: 12' }])[0].content, 'Players: 12')
})

test('SteamDB editor and cards expose separate selection, both evidence fields and localized states', () => {
  const editor = readFileSync(new URL('../views/agent/AgentEditorModal.vue', import.meta.url), 'utf8')
  assert.match(editor, /steamdb_search: \{ label: t\('steamdbSearch.title'\)/)
  assert.match(editor, /steamdbSearchUnavailableReason\(formData.value.config, webSearchProviderList.value\)/)
  const component = readFileSync(new URL('../views/chat/components/tool-results/WebSearchResults.vue', import.meta.url), 'utf8')
  assert.match(component, /v-if="data.source_type === 'steamdb'"/)
  assert.match(component, /\{\{ result.content \}\}/)
  assert.match(component, /steamdbSearch.noResults/)
  const stream = readFileSync(new URL('../views/chat/components/AgentStreamDisplay.vue', import.meta.url), 'utf8')
  assert.match(stream, /return buildWebSearchReferences\(results\)/)
  assert.match(stream, /steamdb_search: 'steamdbSearch.title'/)
  assert.match(stream, /steamdbSearch.found/)
  assert.match(stream, /steamdbSearch.failed/)
})

test('same-URL excerpts keep each metric attached to its own source and date', () => {
  const provider_results = [
    { title: 'Game on release', url: 'https://steamdb.info/app/123/', snippet: 'Price $19.99', content: 'Current players: 100', source: 'Provider A', age: 'yesterday', published_at: '2026-11-11T00:00:00Z' },
    { title: 'Game today', url: 'https://steamdb.info/app/123/', snippet: 'Price $9.99', content: 'Current players: 500', source: 'Provider B', age: 'today', published_at: '2026-11-12T00:00:00Z' },
  ]
  const refs = buildWebSearchReferences([{
    result_index: 1, title: 'Game', url: provider_results[0].url,
    snippet: 'Price $19.99\nPrice $9.99', content: 'Current players: 100\nCurrent players: 500',
    source: provider_results[0].source, age: provider_results[0].age, published_at: provider_results[0].published_at,
    provider_results,
  }])
  assert.equal(refs.length, 1)
  const ref = refs[0]
  assert.equal(ref.metadata?.source, undefined)
  assert.equal(ref.metadata?.age, undefined)
  assert.equal(ref.metadata?.published_at, undefined)
  assert.deepEqual(JSON.parse(ref.metadata!.provider_results), provider_results)
  assert.match(ref.content!, /Provider A · 2026-11-11T00:00:00Z · yesterday[\s\S]*Current players: 100[\s\S]*Provider B · 2026-11-12T00:00:00Z · today[\s\S]*Current players: 500/)
  for (const references of [refs, JSON.parse(JSON.stringify(refs))]) {
    const [item] = buildReferenceList(references)
    assert.equal(item.publishedAt, undefined)
    assert.equal(item.content, ref.content)
  }
  const component = readFileSync(new URL('../views/chat/components/tool-results/WebSearchResults.vue', import.meta.url), 'utf8')
  assert.match(component, /v-for="\(hit, hitIndex\) in result.provider_results"/)
  assert.match(component, /\{\{ hit.source \}\}/)
  assert.match(component, /\{\{ formatDate\(hit.published_at\) \}\}/)
  assert.match(component, /\{\{ hit.age \}\}/)
  assert.match(component, /\{\{ hit.snippet \}\}/)
  assert.match(component, /\{\{ hit.content \}\}/)
})

test('a single provider hit preserves the original date metadata and raw result', () => {
  const hit = { title: 'Game', url: 'https://steamdb.info/app/123/', snippet: 'Current players: 100', source: 'Provider A', published_at: '2026-11-12T00:00:00Z' }
  const [ref] = buildWebSearchReferences([{ result_index: 1, ...hit, provider_results: [hit] }])
  assert.equal(ref.content, hit.snippet)
  assert.equal(ref.metadata?.published_at, hit.published_at)
  assert.deepEqual(JSON.parse(ref.metadata!.provider_results), [hit])
})
