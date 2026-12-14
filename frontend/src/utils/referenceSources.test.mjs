import assert from 'node:assert/strict'
import test from 'node:test'
import {
  buildReferenceSections,
  buildReferenceList,
  getDomainFromUrl,
  normalizeReferenceUrl,
  resolveReferenceHighlightKey,
  resolveReferenceSource,
  shouldShowNoEvidenceNotice,
} from './referenceSources.ts'

test('buildReferenceList separates web and document references', () => {
  const items = buildReferenceList([
    {
      id: 'https://example.com/a',
      chunk_type: 'web_search',
      knowledge_title: 'Example A',
      metadata: { url: 'https://example.com/a', snippet: 'snippet a' },
      content: 'Example A\n\nsnippet a',
    },
    {
      id: 'chunk-1',
      knowledge_id: 'doc-1',
      knowledge_title: 'Policy',
      content: 'refund rules',
    },
  ])

  assert.equal(items.length, 2)
  assert.equal(items[0].kind, 'web')
  assert.equal(items[0].domain, 'example.com')
  assert.equal(items[1].kind, 'document')
})

test('buildReferenceList keeps distinct citations from the same document separate', () => {
  const items = buildReferenceList([
    {
      id: 'chunk-1',
      knowledge_id: 'doc-1',
      knowledge_title: 'Policy',
      content: 'refund rules',
    },
    {
      id: 'chunk-2',
      knowledge_id: 'doc-1',
      knowledge_title: 'Policy',
      content: 'shipping rules',
    },
  ])

  assert.equal(items.length, 2)
  assert.deepEqual(items[0].chunkIds, ['chunk-1'])
  assert.match(items[0].content || '', /refund rules/)
  assert.doesNotMatch(items[0].content || '', /shipping rules/)
  assert.deepEqual(items[1].chunkIds, ['chunk-2'])
  assert.match(items[1].content || '', /shipping rules/)
})

test('buildReferenceList keeps a summary separate from positioned evidence', () => {
  const items = buildReferenceList([
    { id: 'summary', knowledge_id: 'k1', knowledge_title: 'Scan', chunk_type: 'summary', content: 'Summary' },
    { id: 'ocr-1', knowledge_id: 'k1', knowledge_title: 'Scan', chunk_type: 'image_ocr', content: 'Page 1', source_locators: [{ type: 'pdf', page: 1 }] },
  ])
  assert.equal(items.length, 2)
  assert.equal(items[0].chunkId, 'summary')
  assert.equal(items[0].locations, undefined)
  assert.deepEqual(items[1].locations, [{ page: 1 }])
})

test('positioned document references expose only their own page', () => {
  const items = buildReferenceList([
    { id: 'summary', knowledge_id: 'k1', knowledge_title: 'Scan', chunk_type: 'summary', content: 'Summary' },
    { id: 'ocr-7', knowledge_id: 'k1', knowledge_title: 'Scan', content: 'Page 7 evidence', source_locators: [{ type: 'pdf', page: 7 }] },
  ])

  const item = items.find((candidate) => candidate.locations?.length)
  assert.deepEqual(item.locations, [{ page: 7 }])
})

test('document references expose a real heading breadcrumb as their chapter', () => {
  const [item] = buildReferenceList([
    {
      id: 'policy-chunk',
      knowledge_id: 'policy',
      knowledge_title: '退款制度',
      content: '七日内可申请退款',
      context_header: '# 退款政策\n## 申请条件',
    },
  ])

  assert.deepEqual(item.locations, [{ chapter: '退款政策 › 申请条件' }])
})

test('document references leave location empty when the source has none', () => {
  const [item] = buildReferenceList([
    {
      id: 'legacy-chunk',
      knowledge_id: 'legacy',
      knowledge_title: '旧文档',
      content: '没有位置元数据',
      context_header: '# ',
    },
  ])

  assert.equal(item.locations, undefined)
})

test('opening a citation formats its chapter instead of exposing Markdown headings', () => {
  const refs = [{
    id: 'policy-chunk',
    knowledge_id: 'policy',
    knowledge_title: '退款制度',
    content: '七日内可申请退款',
    context_header: '# 退款政策\n## 申请条件',
  }]

  assert.equal(
    resolveReferenceSource(refs, { chunkId: 'policy-chunk', openSource: true })?.contextHeader,
    '退款政策 › 申请条件',
  )
})

test('document references keep each page attached to its own snippet', () => {
  const items = buildReferenceList([
    {
      id: 'page-2',
      knowledge_id: 'policy',
      knowledge_title: 'Policy',
      content: 'Second-page evidence',
      source_locators: [{ type: 'pdf', page: 2 }],
    },
    {
      id: 'page-9',
      knowledge_id: 'policy',
      knowledge_title: 'Policy',
      content: 'Ninth-page evidence',
      source_locators: [{ type: 'pdf', page: 9 }],
    },
  ])

  assert.equal(items.length, 2)
  assert.deepEqual(items[0].locations, [{ page: 2 }])
  assert.match(items[0].content || '', /Second-page evidence/)
  assert.doesNotMatch(items[0].content || '', /Ninth-page evidence/)
  assert.deepEqual(items[1].locations, [{ page: 9 }])
  assert.match(items[1].content || '', /Ninth-page evidence/)
  assert.doesNotMatch(items[1].content || '', /Second-page evidence/)
})

test('same-page chunks still open their own source and snippet', () => {
  const items = buildReferenceList([
    {
      id: 'chunk-1',
      knowledge_id: 'policy',
      knowledge_title: 'Policy',
      content: 'First passage',
      source_locators: [{ type: 'pdf', page: 2 }],
    },
    {
      id: 'chunk-2',
      knowledge_id: 'policy',
      knowledge_title: 'Policy',
      content: 'Second passage',
      source_locators: [{ type: 'pdf', page: 2 }],
    },
  ])

  assert.equal(items.length, 2)
  assert.equal(items[0].chunkId, 'chunk-1')
  assert.match(items[0].content || '', /First passage/)
  assert.equal(items[1].chunkId, 'chunk-2')
  assert.match(items[1].content || '', /Second passage/)
})

test('buildReferenceSections keeps tool results in their own section', () => {
  const sections = buildReferenceSections([
    {
      id: 'mcp-result-1',
      chunk_type: 'tool_result',
      knowledge_title: 'MCP Search',
      content: 'tool output',
      metadata: { source: 'MCP service' },
    },
  ])

  assert.equal(sections.length, 1)
  assert.equal(sections[0].id, 'tools')
  assert.equal(sections[0].items[0].kind, 'tool')
  assert.equal(sections[0].items[0].content, 'tool output')
})

test('resolveReferenceHighlightKey matches web url', () => {
  const refs = [
    {
      id: 'https://news.example.com/post',
      chunk_type: 'web_search',
      metadata: { url: 'https://news.example.com/post/' },
    },
  ]
  const key = resolveReferenceHighlightKey(refs, {
    url: 'https://news.example.com/post',
  })
  assert.equal(key, 'web:https://news.example.com/post')
})

test('resolveReferenceHighlightKey matches any chunk merged into a document item', () => {
  const refs = [
    {
      id: 'chunk-1',
      chunk_ids: ['chunk-1', 'chunk-2'],
      knowledge_id: 'doc-1',
      knowledge_title: 'Policy',
    },
  ]

  assert.equal(
    resolveReferenceHighlightKey(refs, { chunkId: 'chunk-2' }),
    'doc:doc-1:chunk-1',
  )
})

test('resolveReferenceHighlightKey falls back to document title and knowledge base', () => {
  const refs = [
    {
      id: 'available-chunk',
      knowledge_id: 'doc-1',
      knowledge_title: 'Claude Sonnet 5.md',
      knowledge_base_id: 'kb-1',
    },
  ]

  assert.equal(
    resolveReferenceHighlightKey(refs, {
      chunkId: 'cited-chunk-missing-from-legacy-replay',
      documentTitle: 'Claude Sonnet 5.md',
      knowledgeBaseId: 'kb-1',
    }),
    'doc:doc-1:available-chunk',
  )
})

test('normalizeReferenceUrl trims trailing slash', () => {
  assert.equal(
    normalizeReferenceUrl('https://example.com/path/'),
    'https://example.com/path',
  )
})

test('buildReferenceList uses domain instead of raw url title', () => {
  const items = buildReferenceList([
    {
      id: 'http://bj.bendibao.com/xiuxian/202671/384250.shtm',
      chunk_type: 'web_search',
      knowledge_title: 'http://bj.bendibao.com/xiuxian/202671/384250.shtm',
      metadata: {
        url: 'http://bj.bendibao.com/xiuxian/202671/384250.shtm',
        snippet: '根据提供的网页内容...',
      },
      content: '根据提供的网页内容...',
    },
  ])

  assert.equal(items[0].title, 'bj.bendibao.com')
  assert.equal(items[0].domain, 'bj.bendibao.com')
})

test('buildReferenceList prefers metadata title for web references', () => {
  const items = buildReferenceList([
    {
      id: 'https://example.com/post',
      chunk_type: 'web_search',
      knowledge_title: 'https://example.com/post',
      metadata: {
        url: 'https://example.com/post',
        title: 'Example headline',
        snippet: 'snippet text',
      },
    },
  ])

  assert.equal(items[0].title, 'Example headline')
})

test('formatReferenceSnippet strips markdown noise from preview text', async () => {
  const { formatReferenceSnippet } = await import('./referenceSources.ts')
  assert.equal(
    formatReferenceSnippet('... [Free Online Lectures](https://example.com) **Everything I Know**'),
    'Free Online Lectures Everything I Know',
  )
  assert.equal(
    formatReferenceSnippet('![Logo](local://image.jpg) Summary text'),
    'Summary text',
  )
})

test('getDomainFromUrl strips www prefix', () => {
  assert.equal(getDomainFromUrl('https://www.example.com/x'), 'example.com')
})

test('document reference carries its stored original URL', () => {
  const url = 'https://confluence.example.test/wiki/viewpage.action?pageId=127'
  const refs = [{ id: 'chunk-1', knowledge_id: 'doc-1', knowledge_title: 'Runbook', metadata: { source_url: url } }]
  assert.equal(buildReferenceList(refs)[0]?.sourceUrl, url)
})

test('completed answers without any references show the no-evidence notice', () => {
  assert.equal(shouldShowNoEvidenceNotice(true, []), true)
  assert.equal(shouldShowNoEvidenceNotice(true, undefined), true)
  assert.equal(shouldShowNoEvidenceNotice(false, []), false)
  assert.equal(shouldShowNoEvidenceNotice(true, [{ id: 'chunk-1' }]), false)
})
