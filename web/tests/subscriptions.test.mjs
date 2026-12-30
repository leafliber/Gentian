import assert from 'node:assert/strict'
import test from 'node:test'
import { applyGameCodes, setEventReminder } from '../src/setup.ts'
import { setTasks } from '../src/tasks.ts'
import { follows, inCalendar } from '../src/personal.ts'
import {
  channels,
  emptyGameRule,
  eventOverride,
  isMuted,
  mergeGame,
  reminderPlan,
  setMuted,
} from '../src/subscriptions.ts'

const ev = {
  id: 'event',
  aliases: ['previous'],
  kind: 'event',
  game: 'ys',
  start: '2027-01-01T15:00:00Z',
  end: '2027-01-05T16:00:00Z',
}
const now = Date.parse('2027-01-01T12:00:00Z')
const single = () => ({ games: {}, overrides: { previous: true }, email: false })
const code = { mode: 'off', deadline: false, calendar: true }

test('task-only and code-only subscriptions preserve independent reminders and explicit zeroes', () => {
  for (const edit of [(p) => setTasks(p, 'ys', { daily: '' }), (p) => applyGameCodes(p, 'ys', code)]) {
    const p = single()
    const initial = reminderPlan(ev, p, now)
    assert.equal(initial.at, Date.parse(ev.start) - 3600000)
    edit(p)
    assert.deepEqual(p.games.ys.types, [])
    assert.deepEqual(reminderPlan(ev, p, now), initial)
    p.games.ys.before = p.games.ys.last = 0
    edit(p)
    assert.equal(reminderPlan(ev, p, now).at, 0)
  }
})

test('muting, completing and unfollowing are distinct for single and inherited events', () => {
  const p = single()
  assert.equal(eventOverride(ev, p), true)
  p.muted = { previous: true }
  assert(isMuted(ev, p))
  assert(inCalendar(ev, p))
  assert.equal(reminderPlan(ev, p, now).at, 0)
  setMuted(ev, p, false)
  assert(!isMuted(ev, p))
  assert(reminderPlan(ev, p, now).at)
  p.completed = { previous: true }
  assert.equal(reminderPlan(ev, p, now).at, 0)
  assert(inCalendar(ev, p))
  delete p.completed
  setEventReminder(p, ev, false)
  assert(!inCalendar(ev, p))
  p.games.ys = { ...emptyGameRule(), types: ['event'] }
  setMuted(ev, p, true)
  assert(follows(ev, p))
  setEventReminder(p, ev, false)
  assert(!isMuted(ev, p))
  assert(!follows(ev, p))
  setEventReminder(p, ev, true)
  assert(follows(ev, p))
  assert.deepEqual(p.overrides, {})
})

test('only reliable future boundaries are shown, even with mixed date precision', () => {
  const p = single()
  for (const change of [
    { tentative: true },
    { cancelled: true },
    { start: '2027-01-01', end: '2027-01-03' },
    { start: '2027-01-01T12:30:00Z', end: '' },
  ])
    assert.equal(reminderPlan({ ...ev, ...change }, p, now).at, 0)
  const expected = Date.parse(ev.end) - 86400000
  assert.equal(reminderPlan(ev, p, Date.parse(ev.start)).at, expected)
  assert.equal(reminderPlan({ ...ev, start: '2027-01-01' }, p, now).at, expected)
  assert.equal(reminderPlan(ev, p, expected + 1).at, 0)
})

test('code deadline requires an outstanding code, a confirmed time and a deadline preference', () => {
  const e = { ...ev, kind: 'code', drop: 'show' }
  const p = { ...single(), games: { ys: { ...emptyGameRule(), codes: code } } }
  const drop = { end: ev.end, codes: [{ id: 'reward' }] }
  assert.equal(reminderPlan(e, p, now, drop).at, 0)
  p.dropRules = { show: { ...code, deadline: true } }
  assert.equal(reminderPlan(e, p, now, drop).at, Date.parse(ev.end) - 3600000)
  assert.equal(reminderPlan(e, p, now, drop, { reward: true }).at, 0)
  for (const change of [{ conflict: true }, { end: '2027-01-03' }, { codes: [] }])
    assert.equal(reminderPlan(e, p, now, { ...drop, ...change }).at, 0)
})

test('channel status respects device permission, mail availability and the account pause', () => {
  const u = { prefs: { email: true }, email: 'user@example.org', smtp: true, push: true }
  assert.equal(channels(u, true), '邮件、本机推送')
  assert.equal(channels(u, false), '邮件')
  assert.equal(channels({ ...u, smtp: false }, false), '')
  assert.equal(channels({ ...u, email: '', otherPush: true }, false), '其他设备推送')
  assert.equal(channels({ ...u, notificationsPaused: true, otherPush: true }, true), '')
})

test('game edit merges remote task clocks and code changes without reviving removed settings', () => {
  const base = { ...emptyGameRule(), types: ['event', 'version'], tasks: { daily: '' }, codes: code }
  const draft = { ...base, types: ['event'], before: 15 }
  const remote = {
    ...base,
    types: ['event', 'version', 'banner'],
    tasks: { daily: '21:15' },
    codes: { ...code, deadline: true },
  }
  const { rule, conflicts } = mergeGame(base, draft, remote)
  assert.deepEqual(conflicts, [])
  assert.deepEqual(rule, { ...remote, types: ['event', 'banner'], before: 15 })
  const removed = mergeGame(base, draft, { ...emptyGameRule(), types: base.types })
  assert.equal(removed.rule.tasks, undefined)
  assert.equal(removed.rule.codes, undefined)
  assert.deepEqual(mergeGame(base, draft, { ...remote, before: 0 }).conflicts, ['开始前'])
  assert.deepEqual(mergeGame(base, { ...draft, tasks: {} }, remote).conflicts, ['周期任务'])
})
