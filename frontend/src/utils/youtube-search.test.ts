import assert from 'node:assert/strict'
import test from 'node:test'
import { readFileSync } from 'node:fs'
import { isWebSearchResultTool, youtubeSearchUnavailableReason } from './agentWebSearch.ts'
import { buildReferenceList } from './referenceSources.ts'
import { getAgentToolIconName } from './agent-tool-icons.ts'
import { evaluateToolRequirement } from './tool-capabilities.ts'
import type { WebSearchProviderEntity } from '../api/web-search-provider.ts'

const providers = [
  { id: 'explicit', is_default: false },
  { id: 'default', is_default: true },
] as WebSearchProviderEntity[]

test('YouTube readiness distinguishes disabled networking from missing provider without erasing a selection', () => {
  const config = { allowed_tools: ['youtube_search'], web_search_enabled: false, web_search_provider_id: 'explicit' }
  assert.equal(youtubeSearchUnavailableReason(config, providers), 'youtubeSearch.requiresWebSearch')
  config.web_search_enabled = true
  assert.equal(youtubeSearchUnavailableReason(config, []), 'youtubeSearch.requiresProvider')
  assert.equal(youtubeSearchUnavailableReason(config, providers), undefined)
  assert.deepEqual(config.allowed_tools, ['youtube_search'])
})

test('YouTube readiness inherits a workspace default and rejects an unavailable explicit provider', () => {
  assert.equal(youtubeSearchUnavailableReason({ web_search_enabled: true }, providers), undefined)
  assert.equal(youtubeSearchUnavailableReason({ web_search_enabled: true }, providers.slice(0, 1)), 'youtubeSearch.requiresProvider')
  assert.equal(youtubeSearchUnavailableReason({ web_search_enabled: true, web_search_provider_id: 'missing' }, providers), 'youtubeSearch.requiresProvider')
})

test('YouTube results use the shared search citation and history path, with a video icon and no KB prerequisite', () => {
  assert.equal(isWebSearchResultTool('youtube_search'), true)
  assert.equal(isWebSearchResultTool('web_search'), true)
  assert.equal(isWebSearchResultTool('youtube_transcript_import'), false)
  assert.equal(isWebSearchResultTool(undefined), false)
  assert.equal(getAgentToolIconName('youtube_search'), 'video')
  assert.equal(evaluateToolRequirement('youtube_search', { vector: false, keyword: false, wiki: false, graph: false, faq: false }, false).ok, true)
})

test('video results expose search snippets while ordinary web results retain their compact layout', () => {
  const component = readFileSync(new URL('../views/chat/components/tool-results/WebSearchResults.vue', import.meta.url), 'utf8')
  assert.match(component, /v-if="data.source_type === 'youtube' && result.snippet"/)
  assert.match(component, /\{\{ result.snippet \}\}/)
  const stream = readFileSync(new URL('../views/chat/components/AgentStreamDisplay.vue', import.meta.url), 'utf8')
  assert.match(stream, /isWebSearchResultTool\(event\?\.tool_name\).*return 'web_search_results'/)
  assert.match(stream, /if \(isWebSearchResultTool\(toolName\)\)/)
  assert.match(stream, /youtube_search: 'youtubeSearch.title'/)
})


test('replayed video citations preserve the title, summary, source URL and provider date', () => {
  const [item] = buildReferenceList([{
    id: 'https://www.youtube.com/watch?v=dQw4w9WgXcQ',
    chunk_type: 'web_search',
    knowledge_title: 'Video title',
    content: 'Search snippet',
    metadata: { url: 'https://www.youtube.com/watch?v=dQw4w9WgXcQ', snippet: 'Search snippet', published_at: '2026-11-01T00:00:00Z' },
  }])
  assert.equal(item.kind, 'web')
  assert.equal(item.title, 'Video title')
  assert.equal(item.snippet, 'Search snippet')
  assert.equal(item.publishedAt, '2026-11-01T00:00:00Z')
  assert.equal(item.url, 'https://www.youtube.com/watch?v=dQw4w9WgXcQ')
})
