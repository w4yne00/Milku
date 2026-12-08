import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import { parse } from '@vue/compiler-sfc'
import ts from 'typescript'
import { nextTick, ref, watch } from 'vue'

const source = readFileSync(new URL('./IMChannelPanel.vue', import.meta.url), 'utf8')
const { descriptor } = parse(source)
const script = ts.createSourceFile('IMChannelPanel.ts', descriptor.scriptSetup!.content, ts.ScriptTarget.Latest, true)
const statements = script.statements.filter((node) => {
  if (ts.isFunctionDeclaration(node)) {
    return ['editChannel', 'handleSave', 'platformSupportsThread'].includes(node.name?.text ?? '')
  }
  return ts.isExpressionStatement(node) && ts.isCallExpression(node.expression)
    && node.expression.expression.getText(script) === 'watch'
    && node.expression.arguments[0]?.getText(script) === '() => formData.value.platform'
})
const compiled = ts.transpileModule(statements.map((statement) => statement.getText(script)).join('\n'), {
  compilerOptions: { target: ts.ScriptTarget.ES2022 },
}).outputText

async function openChannel(enabled: boolean, platform = 'feishu') {
  const overview = {
    id: 'channel-1', tenant_id: 1, agent_id: 'agent-1', agent_name: 'Operations', platform,
    name: 'On-call notifications', enabled, mode: 'webhook', output_mode: 'stream', locale: 'en-US',
    session_mode: 'user', bot_identity: 'feishu:app-1', created_at: '', updated_at: '',
  }
  const { agent_name: _agentName, ...channel } = overview
  const requests: { id: string; payload: Record<string, unknown> }[] = []
  const state = {
    wizardStep: { value: 0 },
    editingChannel: { value: null },
    editingEnabled: { value: enabled },
    channelNameTouched: { value: false },
    formData: ref({ platform: 'feishu', name: '', credentials: {} as Record<string, string | boolean> }),
    saving: { value: false },
    showCreateDialog: { value: false },
  }
  const actions = runInNewContext(`${compiled}\n({ editChannel, handleSave })`, {
    ...state,
    watch,
    listIMChannels: async () => ({ data: [{ ...channel, credentials_configured: true }] }),
    updateIMChannel: async (id: string, payload: Record<string, unknown>) => {
      requests.push({ id, payload: JSON.parse(JSON.stringify(payload)) })
    },
    defaultCredentials: () => ({}),
    normalizeYunzhijiaCredentials: () => {},
    normalizeOptionalString: (value: string) => value,
    resolvedChannelName: () => state.formData.value.name,
    resetForm: () => {},
    loadChannels: async () => {},
    t: (key: string) => key,
    MessagePlugin: { warning: () => {}, success: () => {}, error: (message: string) => assert.fail(message) },
  })
  await actions.editChannel(overview)
  await nextTick()
  return { state, requests, save: actions.handleSave as () => Promise<void> }
}

test('a saved channel can be renamed without submitting credentials', async () => {
  const { state, requests, save } = await openChannel(true)
  state.formData.value.name = 'Operations notifications'
  await save()

  assert.equal(requests.length, 1)
  assert.equal(requests[0].id, 'channel-1')
  assert.equal(requests[0].payload.name, 'Operations notifications')
  assert.equal('credentials' in requests[0].payload, false)
  assert.equal('credential_updates' in requests[0].payload, false)
})

test('an administrator can repair the endpoint without replacing a channel’s credentials', async () => {
  const { state, requests, save } = await openChannel(false)
  state.editingEnabled.value = true
  state.formData.value.credentials.api_base_url = 'https://im.example.test'
  state.formData.value.credentials.app_secret = ''
  await save()

  assert.equal(requests.length, 1)
  assert.equal(requests[0].payload.enabled, true)
  assert.equal('credentials' in requests[0].payload, false)
  assert.deepEqual(requests[0].payload.credential_updates, { api_base_url: 'https://im.example.test' })
})

test('switching from another platform to edit Mattermost preserves the saved reply setting', async () => {
  const { state, requests, save } = await openChannel(true, 'mattermost')
  state.formData.value.name = 'New channel name'
  await save()

  assert.equal(requests.length, 1)
  assert.equal('credential_updates' in requests[0].payload, false)
})

test('an explicit choice to reply in Mattermost threads is saved', async () => {
  const { state, requests, save } = await openChannel(true, 'mattermost')
  state.formData.value.credentials.post_to_main = false
  await save()

  assert.deepEqual(requests[0].payload.credential_updates, { post_to_main: false })
})
