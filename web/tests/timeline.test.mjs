import { test } from 'node:test'
import assert from 'node:assert/strict'
import { firstMonday, shift, tracks } from '../src/timeline.ts'

const entry = (kind, start, end = '') => ({ id: kind, kind, start, end })
const first = '2026-12-28'
const week = (items, selected = '', ongoing = true) => tracks(items, first, 7, selected, ongoing)

test('week navigation keeps its anchor in view over the new year', () => {
  for (const weeks of [1, 2, 4]) {
    const anchor = '2027-01-01'
    const left = firstMonday(anchor, weeks)
    const next = shift(left, weeks * 7)
    assert.ok(left <= anchor && anchor < next)
    assert.equal(new Date(left).getUTCDay(), 1)
    assert.equal(firstMonday(shift(anchor, weeks * 7), weeks), next)
  }
})

test('all categories are visible, point events stay distinct from ranges', () => {
  const entries = [
    entry('live', '2027-01-03T19:30:00'),
    entry('event', '2026-12-29', '2027-01-02'),
    entry('banner', '', '2027-01-01T11:59:00'),
    entry('version', '2026-12-28T06:00:00'),
    entry('absent', ''),
    entry('outside', '2027-01-04T00:00:00'),
  ]
  const rows = week(entries)
  assert.deepEqual(
    rows.map((r) => [r.item.kind, r.point]),
    [
      ['version', true],
      ['event', false],
      ['banner', true],
      ['live', true],
    ],
  )
  assert.deepEqual(
    week(entries, '2026-12-31').map((r) => r.item.kind),
    ['event'],
  )
  assert.deepEqual(
    week(entries, '2027-01-01', false).map((r) => r.item.kind),
    ['banner'],
  )
  assert.equal(week(entries, '2027-01-02', false)[0].right, (6 / 7) * 100)
})

test('ongoing dates clip to the visible window and can be excluded', () => {
  const range = [entry('event', '2026-12-22', '2027-01-04')]
  const [result] = week(range)
  assert.equal(result.left, 0)
  assert.equal(result.right, 100)
  assert.ok(result.earlier && result.later)
  assert.equal(week(range, '', false).length, 0)
})

test('Beijing instants use local days while date-only notices keep their written day', () => {
  const entries = [entry('live', '2026-12-29T02:00:00+08:00'), entry('version', '2026-12-29')]
  const localDay = new Date(entries[0].start).getDate()
  assert.ok(week(entries, '2026-12-' + localDay).some((r) => r.item.kind === 'live'))
  assert.equal(week(entries, '2026-12-29').find((r) => r.item.kind === 'version').left, (1.5 / 7) * 100)
})

test('wall-clock dates are equally spaced over daylight saving boundaries', () => {
  for (const start of ['2027-03-13', '2027-11-06']) {
    const range = [entry('event', start + 'T12:00:00', shift(start, 2) + 'T12:00:00')]
    const [row] = tracks(range, start, 4, '', true)
    assert.equal(row.left, 12.5)
    assert.equal(row.right, 62.5)
  }
})
