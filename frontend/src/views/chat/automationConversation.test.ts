import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import test from 'node:test'
import { compileTemplate } from '@vue/compiler-sfc'
import * as vue from 'vue'
import ts from 'typescript'
import { isHostApprovalEvent, isModelReview } from './components/hostApproval'

const source = readFileSync(new URL('./index.vue', import.meta.url), 'utf8')
const start = source.indexOf('<div class="input-container"')
const end = source.indexOf('</InputField>', start) + '</InputField>'.length
const compiled = compileTemplate({
  source: `${source.slice(start, end)}</div>`, filename: 'index.vue', id: 'automation-composer',
})
assert.deepEqual(compiled.errors, [])
const exports: any = {}
runInNewContext(ts.transpileModule(compiled.code, {
  compilerOptions: { module: ts.ModuleKind.CommonJS },
}).outputText, {
  exports, require: () => ({
    ...vue, resolveComponent: (name: string) => name, withCtx: (fn: unknown) => fn,
    withDirectives: (node: unknown) => node,
  }),
})
function nodes(node: any): any[] {
  if (!node || typeof node !== 'object') return []
  if (Array.isArray(node)) return node.flatMap(nodes)
  const children = node.children
  return [node, ...(Array.isArray(children) ? nodes(children)
    : children && typeof children === 'object'
      ? Object.values(children).flatMap(slot => typeof slot === 'function' ? nodes(slot()) : []) : [])]
}
function render(kind: string | null, embeddedMode = false) {
  const currentSession = vue.ref(kind === null ? null : { kind })
  const declaration = source.match(/const isAutomationSession = .*;/)![0]
  const isAutomationSession = runInNewContext(`${declaration}\nisAutomationSession`, { currentSession, computed: vue.computed })
  return nodes(exports.render({
    currentSession: currentSession.value, isAutomationSession: isAutomationSession.value,
    embeddedMode, userHasScrolledUp: false, onClickScrollToBottom() {}, t: (key: string) => key,
    focusComposerOnMount: false, isReplying: false, composerLocked: false, session_id: 'session',
    currentAssistantMessageId: '', modelId: '', defaultModelId: '', steerQueue: [],
    isAgentStreamSession: () => true, $slots: {}, backgroundItems: [],
  }, []))
}

test('retired automation conversations have a notice and no composer or approval controls', () => {
  const rendered = render('automation')
  assert.ok(rendered.some(node => node.props?.class === 'automation-session-notice'))
  assert.ok(!rendered.some(node => node.type === 'PendingPromptDock'))
  assert.ok(!rendered.some(node => node.type === 'InputField'))
})

test('normal and embedded conversations keep their composer, while unknown sessions wait for metadata', () => {
  assert.ok(render('chat').some(node => node.type === 'InputField'))
  assert.ok(render('chat').some(node => node.type === 'PendingPromptDock'))
  assert.ok(render(null, true).some(node => node.type === 'InputField'))
  assert.ok(!render(null).some(node => node.type === 'InputField'))
})

test('automation history does not offer fork or rewind actions that lead back to a composer', () => {
  const fork = source.slice(source.indexOf('function forkAffordanceOf('), source.indexOf('// One pass over the transcript'))
  const rewind = source.slice(source.indexOf('function canRewindMessage('), source.indexOf('const FORK_PREFILL_KEY'))
  for (const automation of [true, false]) {
    const actions = runInNewContext(`${fork}\n${rewind}\n({ forkAffordanceOf, canRewindMessage })`, {
      isAutomationSession: { value: automation }, messagesList: [],
      rewindableIds: { value: new Set(['message']) }, resolveForkAffordance: () => ({ canFork: true }),
    })
    assert.equal(actions.forkAffordanceOf('message').canFork, !automation)
    assert.equal(actions.canRewindMessage('message'), !automation)
  }
})

const timelineSource = readFileSync(new URL('./components/AgentStreamDisplay.vue', import.meta.url), 'utf8')
function timelineFilter(readOnly: boolean, deferToolApprovals = false) {
  const start = timelineSource.indexOf('const approvalEvent =')
  const end = timelineSource.indexOf('const showRequestInfo', start)
  const filter = timelineSource.slice(start, end)
  return runInNewContext(ts.transpileModule(filter + '\nhidePromptFromTimeline', {}).outputText, {
    props: { deferToolApprovals },
    usePromptDock: () => ({ readOnlyPrompts: vue.ref(readOnly) }),
    isHostApprovalEvent, isModelReview,
  }) as (event: Record<string, unknown>) => boolean
}

const inlinePrompts = [
  { type: 'agent_prompt_required', kind: 'ask_user' },
  { type: 'agent_prompt_required', kind: 'secure_form' },
  { type: 'mcp_oauth_required' },
  { type: 'tool_approval_required' },
]

test('retired automation timelines hide pending prompts and retain completed prompt records', () => {
  const hidden = timelineFilter(true)
  for (const prompt of inlinePrompts) {
    assert.equal(hidden(prompt), true, JSON.stringify(prompt))
    assert.equal(hidden({ ...prompt, resolved: true }), false, JSON.stringify(prompt))
  }
  assert.equal(hidden({ type: 'tool_call', tool_name: 'search_knowledge' }), false)
})

test('normal chat and embed keep their usual prompt locations', () => {
  const hiddenInChat = timelineFilter(false, true)
  const hiddenInEmbed = timelineFilter(false)
  for (const prompt of inlinePrompts) {
    assert.equal(hiddenInChat(prompt), prompt.type === 'tool_approval_required', JSON.stringify(prompt))
    assert.equal(hiddenInEmbed(prompt), false, JSON.stringify(prompt))
  }
})
