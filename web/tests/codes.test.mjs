import test from 'node:test'
import assert from 'node:assert/strict'
import { codeState, codeExpiry, hasCodeRule, emptyCodes, hasCodes, codeSummary } from '../src/codes.ts'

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
