import { test } from 'node:test'
import assert from 'node:assert/strict'
import { dateOnly, eventStage, period } from '../src/api.ts'
import { moments } from '../src/agenda.ts'

test('a verified poster date does not gain a fabricated reminder clock', () => {
  const event = { title: '小刻 · 作战演练', start: '2026-11-25', end: '', kind: 'event' }
  assert.equal(dateOnly(event), true)
  assert.equal(period(event), '11/25')
  assert.equal(eventStage(event), '作战演练')
  assert.equal(moments([event], false)[0].at, null)
  const linked = { ...event, end: '2026-12-23T11:59:00+08:00' }
  assert.equal(dateOnly(linked), false)
  const [open, close] = moments([linked], false)
  assert.equal(open.at, null)
  assert.equal(close.at, Date.parse(linked.end))
})

test('the original opening date survives when a story has no expiry', () => {
  const entry = { title: '二相乐园游梦记 · 常驻开放', start: '2026-12-23', end: '', kind: 'event' }
  assert.equal(moments([entry], true).length, 0)
  assert.equal(moments([entry], false)[0].day, '2026-12-23')
})
