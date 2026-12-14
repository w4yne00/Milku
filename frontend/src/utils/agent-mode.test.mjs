import assert from 'node:assert/strict'
import test from 'node:test'
import { builtinAgentModeLabelKey } from './agent-mode.ts'
import { BUILTIN_QUICK_ANSWER_ID, BUILTIN_SMART_REASONING_ID } from '../api/agent/ids.ts'

test('builtin modes use the workbench Knowledge Q&A and General Agent labels', () => {
  assert.equal(builtinAgentModeLabelKey(BUILTIN_QUICK_ANSWER_ID), 'input.normalMode')
  assert.equal(builtinAgentModeLabelKey(BUILTIN_SMART_REASONING_ID), 'input.agentMode')
})

test('custom agents keep their own names', () => {
  assert.equal(builtinAgentModeLabelKey('custom-agent'), null)
})
