import { test } from 'node:test'
import assert from 'node:assert/strict'
import { moments, agendaWindow, countdown } from '../src/agenda.ts'

const now = Date.parse('2026-12-26T12:00:00')
const entry = (id, start, end = '', kind = 'event') => ({ id, start, end, kind })
const list = [
  entry('stream', '2026-12-26T20:00:00', '', 'live'),
  entry('event', '2026-12-26T11:00:00', '2026-12-26T17:00:00'),
  entry('update', '2026-12-26T06:00:00', '', 'version'),
  entry('banner', '', '2026-12-26', 'banner'),
]

test('the agenda places now between the earlier and later changes on the local day', () => {
  const view = agendaWindow(moments(list, false), now, 7, '', false)
  assert.equal(view.count, 5)
  assert.equal(view.groups.length, 1)
  const [today] = view.groups
  assert.equal(today.day, '2026-12-26')
  assert.equal(today.nowIndex, 2)
  assert.deepEqual(
    today.entries.map((n) => [n.item.id, n.text]),
    [
      ['update', '更新'],
      ['event', '开始'],
      ['event', '截止'],
      ['stream', '直播'],
      ['banner', '截止'],
    ],
  )
  assert.equal(today.entries.at(-1).at, null)
})

test('end-only mode leaves out starts and does not synthesize missing times', () => {
  const entries = moments(
    [...list, entry('unknown', ''), entry('same', '2026-12-27', '2026-12-27')],
    true,
  )
  assert.deepEqual(
    entries.map((n) => n.item.id),
    ['event', 'banner', 'same'],
  )
  assert.ok(entries.every((n) => n.edge === 'end'))
  assert.equal(moments([entry('same', '2026-12-27', '2026-12-27')], false).length, 1)
})

test('countdown cards only include reliable, future deadlines in the active window', () => {
  const entries = moments(
    [
      ...list,
      entry('expired', '', '2026-12-26T11:00:00'),
      entry('exact', '', '2026-12-26T12:00:00'),
      { ...entry('draft', '', '2026-12-26T12:01:00'), tentative: true },
      { ...entry('cancelled', '', '2026-12-26T12:02:00'), cancelled: true },
      entry('later', '', '2026-12-27T12:00:00'),
      entry('soon', '', '2026-12-26T12:04:00'),
    ],
    false,
  )
  assert.deepEqual(
    agendaWindow(entries, now, 1, '', false).deadlines.map((n) => n.item.id),
    ['soon', 'event'],
  )
})

test('seven days include today, history is optional and selecting a day overrides the range', () => {
  const entries = moments(
    [
      entry('old', '2026-12-25'),
      entry('in', '2027-01-01T23:59:59'),
      entry('out', '2027-01-02T00:00:00'),
    ],
    false,
  )
  const view = agendaWindow(entries, now, 7, '', false)
  assert.equal(view.past, 1)
  assert.equal(view.more, true)
  assert.deepEqual(
    view.groups.map((g) => g.day),
    ['2026-12-26', '2027-01-01'],
  )
  const all = agendaWindow(entries, now, 0, '', true)
  assert.equal(all.more, false)
  assert.deepEqual(
    all.groups.map((g) => g.day),
    ['2026-12-25', '2026-12-26', '2027-01-01', '2027-01-02'],
  )
  const single = agendaWindow(entries, now, 7, '2026-12-25', true)
  assert.equal(single.more, false)
  assert.equal(single.past, 0)
  assert.equal(single.groups[0].nowIndex, -1)
  assert.deepEqual(
    single.groups.map((g) => g.day),
    ['2026-12-25'],
  )
})

test('Beijing time is converted to the viewer’s date, date-only announcements stay fixed', () => {
  const raw = '2026-12-27T01:00:00+08:00'
  const entries = moments([entry('version', raw, '', 'version'), entry('date', '2026-12-27')], false)
  const local = new Date(raw).getDate()
  assert.equal(entries.find((n) => n.item.id === 'version').day, '2026-12-' + local)
  assert.equal(entries.find((n) => n.item.id === 'date').day, '2026-12-27')
})

test('the countdown handles day transitions and never goes negative', () => {
  assert.equal(countdown(now + 90061000, now), '1天 01:01:01')
  assert.equal(countdown(now + 86399000, now), '23:59:59')
  assert.equal(countdown(now + 1, now), '00:00:01')
  assert.equal(countdown(now - 1, now), '00:00:00')
})
test('relative version deadlines remain visible without inventing a calendar end', async () => {
  const { awaitingMaintenance, period, eventTitle } = await import('../src/api.ts')
  const open = {
    ...entry('festival', '2026-12-23T12:00:00'),
    game: 'endfield',
    evidence: '活动时间 2026/12/23 12:00 - 版本更新维护前',
  }
  const next = { ...entry('maintenance', '2026-12-28T06:00:00', '', 'version'), game: open.game }
  assert.match(period(open), /版本维护前/)
  assert.equal(awaitingMaintenance(open, [next], now), true)
  const after = Date.parse('2026-12-28T06:00:01')
  assert.equal(awaitingMaintenance(open, [next], after), false)
  assert.equal(awaitingMaintenance(open, [{ ...next, tentative: true }], after), true)
  assert.equal(awaitingMaintenance(open, [{ ...next, game: 'ak' }], after), true)
  assert.deepEqual(moments([open], true), [])
  assert.equal(
    eventTitle({ game: 'planet', title: '「星海唤舟」限时上新：「云朵」「月亮」' }),
    '云朵、月亮',
  )
})
test('a patch with no exact start grants only a deadline reminder before maintenance', async () => {
  const { beforeSeason } = await import('../src/api.ts')
  const item = {
    ...entry('season', '', '2027-03-11T03:59:00+08:00'),
    game: 'roco',
    evidence: '结束时间：2027年3月11日 03:59',
  }
  const patch = { ...entry('update', '2026-12-31T00:00:00+08:00', '', 'version'), game: 'roco' }
  assert.equal(beforeSeason(item, [patch], now), '仅知截止')
  assert.equal(
    beforeSeason({ ...item, evidence: '版本更新后至2027年03月11日03:59' }, [patch], now),
    '更新后开放',
  )
  assert.equal(beforeSeason(item, [{ ...patch, tentative: true }], now), '')
  assert.equal(beforeSeason(item, [patch], Date.parse('2027-01-01T00:00:00+08:00')), '')
  assert.deepEqual(
    moments([item], false).map((m) => m.edge),
    ['end'],
  )
})
