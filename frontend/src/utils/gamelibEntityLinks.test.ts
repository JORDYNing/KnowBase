import assert from 'node:assert/strict'
import test from 'node:test'

import { marked } from 'marked'

import { renderChatMarkdown } from './chatMarkdownRenderer.ts'
import { parseGamelibEntityURI, renderGamelibEntityLinks } from './gamelibEntityLinks.ts'

const LABELS = { kb: '知识库', doc: '文档', chunk: '片段' }
const KB_ID = 'kb-0001'
const DOC_ID = '00000001-0000-4000-8000-000000000001'

test('parseGamelibEntityURI accepts only whole durable URIs', () => {
  assert.deepEqual(parseGamelibEntityURI(`gamelib://kb/${KB_ID}`), { kind: 'kb', id: KB_ID })
  assert.deepEqual(parseGamelibEntityURI(`Gamelib://DOC/${DOC_ID}`), { kind: 'doc', id: DOC_ID })
  assert.equal(parseGamelibEntityURI('gamelib://kb/'), null)
  assert.equal(parseGamelibEntityURI('gamelib://user/1'), null)
  assert.equal(parseGamelibEntityURI(`see gamelib://kb/${KB_ID}`), null)
  assert.equal(parseGamelibEntityURI('javascript:alert(1)'), null)
})

test('markdown links to gamelib URIs keep their text and become entity links', () => {
  const html = renderGamelibEntityLinks(
    `<p>存入 <a href="gamelib://kb/${KB_ID}">每日热榜</a> 即可</p>`,
    LABELS,
  )
  assert.equal(
    html,
    '<p>存入 <span class="gamelib-entity-link" role="link" tabindex="0" title="知识库" ' +
      `data-entity-kind="kb" data-entity-id="${KB_ID}">每日热榜</span> 即可</p>`,
  )
})

test('bare gamelib URIs in prose show the real ID with the kind as tooltip', () => {
  const html = renderGamelibEntityLinks(`<p>参考 gamelib://doc/${DOC_ID}。</p>`, LABELS)
  assert.match(html, new RegExp(`title="文档" data-entity-kind="doc" data-entity-id="${DOC_ID}">${DOC_ID}</span>。`))
  assert.doesNotMatch(html, /gamelib:\/\//)
})

test('gamelib URIs inside code, pre and ordinary links are left alone', () => {
  const input =
    `<p><code>gamelib://kb/${KB_ID}</code></p>` +
    `<pre><code>gamelib://kb/${KB_ID}</code></pre>` +
    `<p><a href="https://example.com">gamelib://kb/${KB_ID}</a></p>`
  assert.equal(renderGamelibEntityLinks(input, LABELS), input)
})

test('renderChatMarkdown renders gamelib links only when labels are supplied', () => {
  const markdown = `把结果写入 [热榜知识库](gamelib://kb/${KB_ID})，并参考 gamelib://doc/${DOC_ID}`
  const options = {
    renderer: new marked.Renderer(),
    escapeMarkdown: (text: string) => text,
    sanitizeHtml: (html: string) => html,
  }
  const plain = renderChatMarkdown(markdown, options)
  assert.doesNotMatch(plain, /gamelib-entity-link/)

  const linked = renderChatMarkdown(markdown, { ...options, entityLinkLabels: LABELS })
  assert.match(linked, new RegExp(`data-entity-kind="kb" data-entity-id="${KB_ID}">热榜知识库</span>`))
  assert.match(linked, new RegExp(`data-entity-kind="doc" data-entity-id="${DOC_ID}">${DOC_ID}</span>`))
  assert.doesNotMatch(linked, /href="gamelib:/)
})
