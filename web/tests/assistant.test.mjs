import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  allScopes,
  assistantInvitePath,
  installPrompt,
  describeBriefing,
  granted,
  jobPrompt,
} from '../src/assistant.ts'

test('the home invitation opens the weekly example without prompting connected or unknown accounts', () => {
  assert.equal(assistantInvitePath(), '')
  assert.equal(assistantInvitePath({ id: '' }), '/skills/gentian?example=weekly')
  assert.equal(
    assistantInvitePath({ id: 'alice', assistantConnected: false }),
    '/subscriptions/ai?example=weekly',
  )
  assert.equal(assistantInvitePath({ id: 'alice', assistantConnected: true }), '')
  assert.equal(assistantInvitePath({ id: 'alice' }), '')
})

test('existing task permission stays independent from optional writes', () => {
  assert.deepEqual(granted({ writable: false, writes: [] }), [])
  assert.deepEqual(
    granted({ writable: true }).map((p) => p.scope),
    ['completion:write'],
  )
  const consent = granted({ writable: false, writes: ['codes:write', 'changes:write'] })
  assert.deepEqual(
    consent.map((p) => p.scope),
    ['codes:write', 'changes:write'],
  )
  assert.equal(new Set(allScopes.split(',')).size, 5)
})

test('briefing review and client instruction use the same timezone and time', () => {
  const prefs = {
    timezone: 'America/Los_Angeles',
    time: '19:30',
    range: 'week',
    sections: ['daily', 'codes', 'changes'],
    skipEmpty: true,
    dedupe: true,
  }
  const preview = describeBriefing(prefs).join(' ')
  const prompt = jobPrompt(prefs)
  for (const label of [prefs.time, prefs.timezone]) {
    assert.ok(preview.includes(label))
    assert.ok(prompt.includes(label))
  }
  assert.match(preview, /未完成日常、未兑换口令、未读变动/)
  assert.doesNotMatch(preview, /周常/)
  assert.deepEqual(JSON.parse(prompt.match(/\{.*?\}/)[0]), { scheduled: true })
  assert.doesNotMatch(
    prompt,
    /set_completion|set_code_marks|set_event_completion|set_changes_seen|preview_subscription/,
  )
})

test('one install prompt uses the public origin, never the client name, session or query string', () => {
  const prompt = installPrompt(
    'https://user:secret@example.test:8443/subscriptions/ai?token=private#fragment',
  )
  assert.ok(prompt.includes('https://example.test:8443/skills/gentian/SKILL.md'))
  assert.ok(prompt.includes('https://example.test:8443/mcp'))
  assert.match(prompt, /OAuth.*默认只读/)
  assert.ok(prompt.includes(allScopes))
  assert.match(prompt, /list_subscriptions/)
  assert.doesNotMatch(prompt, /secret|private|fragment|Codex|Claude|ChatGPT|VS Code|\.claude/)
})
