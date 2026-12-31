import { test } from 'node:test'
import assert from 'node:assert/strict'
import { eventTitle, versionDisplay } from '../src/api.ts'
import {
  follows,
  inCalendar,
  hasCompletion,
  setCompletion,
  showDrop,
  pendingCodes,
  homeCodes,
  phase,
  actionable,
  homeDeadlines,
  closing,
  byDeadline,
  todayFocus,
  cluster,
  briefs,
  changeText,
} from '../src/personal.ts'

const now = Date.parse('2026-12-29T12:00:00')
const row = (id, patch = {}) => ({
  id,
  doc: id,
  game: 'ys',
  kind: 'event',
  title: id,
  start: '2026-12-28T10:00:00',
  end: '2026-12-29T21:00:00',
  summary: '',
  evidence: '',
  ...patch,
})
const prefs = () => ({ games: { ys: { types: ['event', 'live'] } }, overrides: {} })

test('personal calendars respect category, explicit and inherited rules and unconfirmed dates', () => {
  const p = prefs()
  const ev = row('a', { aliases: ['old'] })
  assert.equal(inCalendar(ev, p), true)
  assert.equal(inCalendar({ ...ev, tentative: true }, p), false)
  assert.equal(inCalendar(row('v', { kind: 'version' }), p), false)
  assert.equal(inCalendar(row('b', { game: 'sr' }), p), false)
  p.overrides.old = false
  assert.equal(follows(ev, p), false)
  p.overrides.a = true
  assert.equal(inCalendar(ev, p), true)
  p.overrides.b = true
  assert.equal(inCalendar(row('b', { game: 'sr' }), p), true)
})

test('one completion follows a merged event through undo without altering reminders', () => {
  const p = { ...prefs(), overrides: { a: true }, completed: { old: true, b: true } }
  const ev = row('a', { aliases: ['old'] })
  assert.equal(hasCompletion(ev, p), true)
  setCompletion(ev, p, false)
  assert.equal(hasCompletion(ev, p), false)
  setCompletion(ev, p, true)
  assert.deepEqual(p.completed, { a: true, b: true })
  assert.deepEqual(p.overrides, { a: true })
  assert.deepEqual(p.games, prefs().games)
})

test('viewing subscribed codes and enabling calendar deadlines are independent', () => {
  const p = prefs()
  const d = { id: 'drop', game: 'ys' }
  const deadline = row('d', { kind: 'code', drop: d.id })
  assert.equal(showDrop(d, p), true)
  assert.equal(showDrop({ ...d, game: 'ww' }, p), false)
  assert.equal(showDrop({ ...d, game: 'ww' }), true)
  assert.equal(inCalendar(deadline, p), false)
  p.dropRules = { drop: { mode: 'each' } }
  assert.equal(follows(deadline, p), true)
  assert.equal(inCalendar(deadline, p), false)
  p.dropRules.drop.calendar = true
  assert.equal(inCalendar(deadline, p), true)
  assert.equal(showDrop({ ...d, game: 'ww' }, p), true)
})

test('only available and unmarked codes appear on the homepage in expiry order', () => {
  const drop = (id, end, codes = [{ id }]) => ({ id, game: 'ys', end, anchor: now / 1000, codes })
  const drops = [
    drop('later', '2026-12-30'),
    drop('expired', '2026-12-23'),
    drop('future', '', []),
    drop('sooner', '2026-12-29T18:00:00', [{ id: 'a' }, { id: 'b', revoked: true }, { id: 'c' }]),
  ]
  assert.deepEqual(
    pendingCodes(drops, { a: true }, now).map((t) => t.code.id),
    ['c', 'later'],
  )
  assert.equal(pendingCodes(drops, { a: true, c: true, later: true }, now).length, 0)
})

test('the guest homepage only shows pending livestream codes without changing the shared list', () => {
  const drop = (id, end, category) => ({ id, end, category, anchor: now / 1000, codes: [{ id }] })
  const drops = [
    drop('permanent', '', 'permanent'),
    drop('welfare', '2026-12-29T13:00:00', 'welfare'),
    drop('expired', '2026-12-29T12:00:00'),
    drop('later', '2026-12-31'),
    {
      ...drop('sooner', '2026-12-30'),
      codes: [{ id: 'first' }, { id: 'withdrawn', revoked: true }, { id: 'second' }, { id: 'third' }],
    },
  ]
  const pending = pendingCodes(drops, {}, now)
  const ids = (codes) => codes.map(({ code }) => code.id)
  assert.deepEqual(ids(homeCodes(pending, false)), ['first', 'second', 'third', 'later'])
  assert.deepEqual(ids(homeCodes(pending, true)), [
    'welfare',
    'first',
    'second',
    'third',
    'later',
    'permanent',
  ])
  const marks = { first: true, second: true, third: true }
  assert.deepEqual(ids(homeCodes(pendingCodes(drops, marks, now), false)), ['later'])
  const marked = pendingCodes(drops, { ...marks, later: true }, now)
  assert.deepEqual(homeCodes(marked, false), [])
  assert.deepEqual(ids(marked), ['welfare', 'permanent'])
})

test('tasks require an active confirmed playable event and sort by real deadline', () => {
  const e = row('a')
  assert.equal(actionable(e, [], now), true)
  assert.equal(closing(e, [], now), true)
  for (const patch of [
    { cancelled: true },
    { tentative: true },
    { kind: 'version' },
    { kind: 'live' },
    { kind: 'code' },
    { start: '2026-12-29T18:00:00' },
    { end: '2026-12-29T12:00:00' },
  ]) {
    assert.equal(actionable({ ...e, ...patch }, [], now), false)
  }
  assert.equal(actionable({ ...e, start: '', evidence: '即日起至12月29日' }, [], now), true)
  assert.equal(phase({ ...e, end: '2026-12-29' }, [], now), '进行中')
  assert.deepEqual(
    [row('b', { end: '2026-12-29' }), row('c', { end: '' }), e].sort(byDeadline).map((e) => e.id),
    ['a', 'b', 'c'],
  )
})

test('a signed-in user can finish a confirmed deadline-only item without a fabricated start', () => {
  const e = row('sr-deadline', { game: 'sr', start: '', title: '专题展示页现已上线' })
  assert.equal(actionable(e, [e], now), true)
  const roco = { ...e, game: 'roco' }
  const future = row('update', { kind: 'version', game: 'roco', start: '2026-12-29T15:00:00' })
  assert.equal(actionable(roco, [future, roco], now), false)
  assert.equal(actionable({ ...e, end: '' }, [], now), false)
})
test('home countdown uses only personal unfinished precise deadlines in the next seven local dates', () => {
  const p = prefs()
  p.games.ys.types.push('banner')
  const all = [
    row('b', { kind: 'banner', end: '2027-01-04T22:00:00' }),
    row('a', { start: '' }),
    row('guest', { game: 'sr' }),
    row('done', { aliases: ['old'] }),
    row('uncertain', { tentative: true }),
    row('cancelled', { cancelled: true }),
    row('expired', { end: '2026-12-29T12:00:00' }),
    row('live', { kind: 'live' }),
    row('date', { end: '2026-12-29' }),
    row('later', { end: '2027-01-05T00:00:00' }),
    row('future', { start: '2026-12-29T14:00:00' }),
  ]
  p.completed = { old: true }
  const select = (at) =>
    homeDeadlines(
      all.filter((e) => follows(e, p) && !hasCompletion(e, p)),
      all,
      at,
    )
  assert.deepEqual(
    select(now).map((n) => n.item.id),
    ['a', 'b'],
  )
  setCompletion(all[1], p, true)
  assert.deepEqual(
    select(now).map((n) => n.item.id),
    ['b'],
  )
  setCompletion(all[1], p, false)
  assert.equal(
    select(Date.parse(all[1].end)).some((n) => n.item.id === 'a'),
    false,
  )
})

test('today prioritizes deadlines, keeps a single row per event and skips expired, tentative and code entries', () => {
  const events = [
    row('e', { start: '2026-12-29T09:00:00' }),
    row('live', { kind: 'live', start: '2026-12-29T18:00:00', end: '' }),
    row('done', { start: '2026-12-29T08:00:00', end: '2026-12-29T10:00:00' }),
    row('code', { kind: 'code' }),
    row('t', { tentative: true }),
    row('next', { end: '2026-12-30' }),
  ]
  const f = todayFocus(events, now)
  assert.deepEqual(
    f.today.map((n) => [n.item.id, n.edge]),
    [
      ['e', 'end'],
      ['live', 'start'],
    ],
  )
  assert.equal(f.next.item.id, 'next')
  assert.equal(
    todayFocus(
      ['a', 'b', 'c', 'd'].map((game) => row(game, { game })),
      now,
    ).today.length,
    3,
  )
})

test('today groups exact deadlines by game before applying its three-slot limit', () => {
  const ak = ['a', 'b', 'c', 'd'].map((id) =>
    row(id, { game: 'ak', kind: id === 'd' ? 'banner' : 'event' }),
  )
  const events = [
    ...ak,
    row('sr', { game: 'sr' }),
    row('next', { game: 'ak', end: '2026-12-29T21:01:00' }),
  ]
  const groups = todayFocus(events, now).today
  assert.deepEqual(
    groups.map((g) => g.entries.map((e) => e.id)),
    [['a', 'b', 'c', 'd'], ['sr'], ['next']],
  )
  assert.equal(todayFocus(events.slice(1), now).today[0].key, groups[0].key)
  assert.equal(todayFocus(events, Date.parse('2026-12-29T21:00:00')).today[0].item.id, 'next')
  for (const times of [{ start: '2026-12-29T16:00:00', end: '' }, { end: '2026-12-29' }]) {
    assert.equal(
      todayFocus(
        ak.map((e) => ({ ...e, ...times })),
        now,
      ).today.length,
      3,
    )
  }
})

test('cluster keeps all affected events in the first three-hour multi-game window', () => {
  const a = row('a'),
    b = row('b'),
    c = row('c', { game: 'sr', end: '2026-12-29T18:00:00' })
  assert.deepEqual(cluster([a, b], now), [])
  const early = row('early', { end: '2026-12-29T12:30:00' })
  assert.deepEqual(
    cluster([a, b, c, early], now).map((e) => e.id),
    ['early', 'c', 'a', 'b'],
  )
  for (const end of ['2026-12-29', '2026-12-29T17:59:59', '2026-12-30T00:00:00']) {
    assert.deepEqual(cluster([a, { ...c, end }], now), [])
  }
  assert.deepEqual(
    cluster([a, b, c, { ...c, id: 'v', tentative: true }], now).map((e) => e.id),
    ['c', 'a', 'b'],
  )
  assert.deepEqual(
    cluster(
      [
        { ...a, end: '2027-01-05T10:00:00' },
        { ...c, end: '2027-01-05T11:00:00' },
      ],
      now,
    ),
    [],
  )
})

test('briefs prefer a source excerpt, skip stale entries and deduplicate announcements', () => {
  const list = [
    row('a', { method: 'ai', summary: '完成每日挑战，即可获得限定道具' }),
    row('b', { doc: 'a', brief: '冒险等阶达到二十级后解锁此挑战' }),
    row('c', { method: 'ai', summary: '明日 10:00 开始领取奖励' }),
    row('d', { brief: '完成每日挑战，即可获得限定道具', end: '2026-12-28' }),
  ]
  assert.deepEqual(
    briefs(list, list, now).map((n) => [n.item.id, n.label]),
    [['b', '参与条件']],
  )
})

test('briefs show different games first and keep additional excerpts available for rotation', () => {
  const list = ['ys', 'ys', 'ak', 'sr'].map((game, i) =>
    row(String(i), { game, updated: 100 - i, brief: '活动期间可以获得活动限定奖励。' }),
  )
  assert.deepEqual(
    briefs(list, list, now).map((n) => n.item.id),
    ['0', '2', '3', '1'],
  )
})

test('change labels and before/after values describe the affected boundary', () => {
  const previous = row('a')
  assert.deepEqual(
    changeText({ reason: '时间变更', previous, current: { ...previous, end: '2026-12-29T19:00:00' } }),
    { label: '提前截止', before: '12/29 21:00', after: '12/29 19:00' },
  )
  assert.equal(
    changeText({ reason: '时间已确认', previous: { ...previous, tentative: true }, current: previous })
      .before,
    '待确认',
  )
  assert.equal(
    changeText({ reason: '日程取消', previous, current: { ...previous, cancelled: true } }).after,
    '已取消',
  )
})

test('version slides use the corresponding announcement headline in either word order', () => {
  const v = row('v', { title: '版本维护', kind: 'version' })
  for (const sourceTitle of ['3.4版本「长日终尽」更新公告', '「长日终尽」 3.4版本内容说明']) {
    assert.deepEqual(versionDisplay({ ...v, sourceTitle }), { title: '长日终尽', badge: '3.4 版本' })
  }
  assert.equal(eventTitle({ ...v, sourceTitle: '12月24日04:20闪断更新公告' }), '闪断更新')
  assert.equal(eventTitle({ ...v, sourceTitle: '「无关海报」活动预告' }), '版本维护')
})
