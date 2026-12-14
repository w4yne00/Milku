import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import vm from 'node:vm'
import ts from 'typescript'
import {
  buildReferenceList,
  mergeCitationReferences,
  resolveReferenceSource,
  shouldShowNoEvidenceNotice,
} from '../../../utils/referenceSources'

const source = readFileSync(new URL('./AgentStreamDisplay.vue', import.meta.url), 'utf8')
const toolReferences = source.slice(source.indexOf('function getToolReferenceItems('), source.indexOf('\nconst canOpenToolReferences'))
const drawerReferences = source.slice(source.indexOf('const getReferencesForDrawer = ('), source.indexOf('\nconst openReferencesDrawer = ('))
const notice = source.match(/v-if="(shouldShowNoEvidenceNotice\([^"]+\))"/)![1]
const code = ts.transpileModule(`${toolReferences}\n${drawerReferences}\n({
  references: getReferencesForDrawer,
  toolReferences: getToolReferenceItems,
  showNotice: (done) => { const event = { done }; return ${notice} },
})`, { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText

function fixture(session: Record<string, unknown>) {
  return vm.runInNewContext(code, {
    props: { session }, session, mergeCitationReferences, shouldShowNoEvidenceNotice,
    isMcpTool: () => false, WIKI_ISSUE_TOOL_NAMES: new Set(), WIKI_EDIT_TOOL_NAMES: new Set(),
    getToolKnowledgeBaseId: (data: any) => data.knowledge_base_id,
  })
}

const result = {
  chunk_id: 'chunk-1', knowledge_id: 'doc-1', knowledge_base_id: 'kb-1',
  knowledge_title: '退款政策', knowledge_filename: '退款政策.pdf', content: '申请退款的条件。',
  source_locators: [{ type: 'pdf', page: 7 }], context_header: '# 退款政策\n## 申请条件',
}
const event = { tool_name: 'search_knowledge', tool_data: { results: [result] } }

for (const tool_name of ['search_knowledge', 'knowledge_search']) {
  test(`${tool_name} cards retain each chunk's actual page, chapter and source target`, () => {
    const state = fixture({})
    const refs = state.toolReferences({ ...event, tool_name, tool_data: { results: [result, {
      ...result, chunk_id: 'chunk-2', content: '退款到账时间。',
      source_locators: [{ type: 'pdf', page: 9 }], context_header: '# 退款政策\n## 到账时间',
    }] } })
    const items = buildReferenceList(refs)
    assert.equal(items.length, 2)
    assert.equal(items[0]!.fileName, '退款政策.pdf')
    assert.deepEqual(items[0]!.locations, [{ page: 7 }, { chapter: '退款政策 › 申请条件' }])
    assert.deepEqual(items[1]!.locations, [{ page: 9 }, { chapter: '退款政策 › 到账时间' }])
    const target = resolveReferenceSource(refs, { chunkId: 'chunk-2', openSource: true })!
    assert.equal(target.contextHeader, '退款政策 › 到账时间')
    assert.equal(target.locators?.[0]?.page, 9)
    assert.equal(target.content, '退款到账时间。')
  })
}

test('tool references without parser positions do not invent a page or chapter', () => {
  const state = fixture({})
  const refs = state.toolReferences({ ...event, tool_data: { results: [{
    ...result, source_locators: undefined, context_header: undefined,
  }] } })
  assert.equal(buildReferenceList(refs)[0]!.locations, undefined)
})

for (const knowledge_references of [undefined, []]) {
  test(`restored tool sources suppress the no-evidence notice when aggregate is ${JSON.stringify(knowledge_references)}`, () => {
    const state = fixture({ knowledge_references, agentEventStream: [event] })
    assert.equal(state.references().length, 1, 'the source drawer has a usable citation')
    assert.equal(state.showNotice(true), false, 'the answer must agree with its source drawer')
    assert.equal(state.showNotice(false), false)
  })
}

test('aggregated citations suppress the notice without any saved tool events', () => {
  const state = fixture({ knowledge_references: [{ id: 'chunk-1', knowledge_id: 'doc-1' }] })
  assert.equal(state.showNotice(true), false)
})

test('the notice appears only after completion when no source can be opened', () => {
  for (const agentEventStream of [[], [{ ...event, pending: true }], [
    { ...event, tool_data: { results: [] } },
  ]]) {
    const state = fixture({ knowledge_references: [], agentEventStream })
    assert.equal(state.references().length, 0)
    assert.equal(state.showNotice(false), false)
    assert.equal(state.showNotice(true), true)
  }
})
