import test from 'node:test'
import assert from 'node:assert/strict'
import {
  codeBoard,
  codeCountdownAt,
  codeDeadline,
  codeState,
  codeExpiry,
  hasCodeRule,
  emptyCodes,
  hasCodes,
  codeSummary,
} from '../src/codes.ts'

const at = Date.parse('2026-12-30T20:00:00+08:00')
const preview = { start: '2026-12-30T20:00:00+08:00', anchor: at / 1000, codes: [] }
const active = { ...preview, codes: [{ value: '000零Ab' }] }
test('broadcast, code availability and withdrawal have different lifetimes', () => {
  assert.equal(codeState(preview, at - 1), '即将开播')
  assert.equal(codeState(preview, at), '等待发码')
  assert.equal(codeState(active, at), '已公布')
  assert.equal(codeExpiry(active, at), '官方暂未注明截止时间')
  assert.equal(codeState(active, at + 72 * 3600000), '时效未知')
  const revoked = { ...active, codes: [{ revoked: true }] }
  assert.equal(codeState(revoked, at), '已撤回')
  assert.equal(codeState({ ...active, codes: [...active.codes, ...revoked.codes] }, at), '已公布')
})
test('deadline respects the declared precision and Beijing midnight', () => {
  const midnight = Date.parse('2027-01-01T00:00:00+08:00')
  const day = { ...active, end: '2026-12-31' }
  assert.equal(codeState(day, midnight - 1000), '已公布')
  assert.equal(codeState(day, midnight), '已过期')
  assert.doesNotMatch(codeExpiry(day, at), /剩余/)
  const timed = { ...active, end: '2027-01-01T00:00:00+08:00' }
  assert.match(codeExpiry(timed, midnight - 50000), /剩余 1 分钟/)
  assert.equal(codeState(timed, midnight), '已过期')
  assert.match(codeExpiry({ ...active, conflict: true }, at), /核对/)
})
test('only confirmed times can drive the code countdown', () => {
  const timed = { ...active, end: '2026-12-31T20:00:00+08:00' }
  assert.equal(codeCountdownAt(timed), at + 86400000)
  assert.equal(codeCountdownAt({ ...timed, category: 'welfare' }), at + 86400000)
  assert.equal(codeCountdownAt({ ...timed, conflict: true }), null)
  assert.equal(codeCountdownAt({ ...timed, category: 'permanent' }), null)
  assert.equal(codeCountdownAt({ ...active, end: '2026-12-31' }), null)
  assert.equal(codeCountdownAt({ ...active, end: 'invalid time' }), null)
  assert.equal(codeCountdownAt(active), null)
})
test('existing subscriptions stay silent until explicitly enabled', () => {
  assert.equal(hasCodeRule(undefined), false)
  assert.equal(hasCodeRule(emptyCodes()), false)
  assert.equal(hasCodeRule({ ...emptyCodes(), calendar: true }), true)
  assert.equal(
    codeSummary({ ...emptyCodes(), mode: 'first', deadline: true }),
    '首批提醒 · 截止前 1 小时',
  )
  assert.equal(['ys', 'sr', 'zzz', 'ww'].every(hasCodes), true)
  assert.equal(hasCodes('ak'), false)
})
test('the redemption page prioritizes pending codes by actual expiry and keeps old sessions separate', () => {
  const drop = (id, end, patch = {}) => ({ ...active, id, codes: [{ id }], end, ...patch })
  const list = [
    drop('waiting', '', { codes: [] }),
    drop('withdrawn', '', { codes: [{ id: 'w', revoked: true }] }),
    drop('marked', '2026-12-31T04:00:00+08:00'),
    drop('day', '2026-12-31'),
    drop('exact', '2026-12-31T15:30:00Z'),
    drop('unknown', ''),
    drop('expired', '2026-12-30T12:00:00Z'),
    drop('mixed', '2026-12-31T01:30:00+08:00', {
      codes: [{ id: 'x', revoked: true }, { id: 'y' }, { id: 'z' }],
    }),
  ]
  const marks = { marked: true, z: true }
  const board = codeBoard(list, marks, at)
  assert.deepEqual(
    board.active.map((d) => d.id),
    ['mixed', 'exact', 'day', 'unknown'],
  )
  assert.deepEqual(
    board.pending.map((n) => n.code.id),
    ['y', 'exact', 'day', 'unknown'],
  )
  assert.deepEqual(
    board.finished.map((d) => d.id),
    ['marked'],
  )
  assert.deepEqual(
    board.waiting.map((d) => d.id),
    ['waiting'],
  )
  assert.deepEqual(
    board.history.map((d) => d.id),
    ['withdrawn', 'expired'],
  )
  assert.equal(codeState(list[3], Date.parse('2026-12-31T23:59:59.999+08:00')), '已公布')
  assert.equal(codeState(list[3], Date.parse('2026-12-31T16:00:00Z')), '已过期')
  assert.doesNotMatch(codeDeadline(list[3], at), /:/)
  assert.match(codeDeadline(list[4], at), /本地时间/)
  assert.doesNotMatch(codeExpiry({ ...list[4], conflict: true }, at), /剩余|\d\d:/)
  list[2].codes.push({ id: 'new' })
  assert.equal(codeBoard(list, marks, at).finished.length, 0)
  assert.equal(codeBoard(list, marks, at + 72 * 3600 * 1000).pending.length, 0)
})
