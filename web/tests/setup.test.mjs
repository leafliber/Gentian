import test from 'node:test'
import assert from 'node:assert/strict'
import {
  applyGameCodes,
  addGames,
  newGameIds,
  gameCodesSetup,
  applyRules,
  calendarLinks,
  hasCalendarItems,
  setEventReminder,
  upcoming,
  validSelection,
} from '../src/setup.ts'

const silent = { mode: 'off', calendar: false, deadline: false }
const rule = { types: ['event', 'version'], before: 60, last: 1440 }
const prefs = () => ({ games: {}, overrides: {}, email: false })
const event = {
  id: 'event',
  game: 'ys',
  kind: 'event',
  aliases: ['alias'],
  start: '2027-01-01T04:00:00Z',
  end: '2027-01-11T11:00:00Z',
}

test('mixed selections keep each game independent, preserving single-show and other account choices', () => {
  const p = {
    ...prefs(),
    dropRules: { show: { ...silent, mode: 'first' } },
    calendarMode: 'both',
    email: true,
  }
  const selected = { ...rule, codes: { ...silent, mode: 'each' } }
  applyRules(p, ['ys', 'sr', 'ak'], selected)
  assert.equal(p.games.ys.codes.mode, 'each')
  assert.equal(p.games.ak.codes, undefined)
  p.games.sr.types.pop()
  p.games.sr.codes.mode = 'off'
  assert.deepEqual(p.games.ys, selected)
  assert.deepEqual(p.games.ak, rule)
  assert.equal(p.dropRules.show.mode, 'first')
  assert.equal(p.calendarMode, 'both')
  assert(p.email)
  assert(hasCalendarItems(p))
})
test('empty selections and unsupported code-only combinations cannot be submitted', () => {
  const codesOnly = { ...rule, types: [], codes: { ...silent, mode: 'first' } }
  assert(!validSelection([], rule))
  assert(!validSelection(['ys'], { ...codesOnly, codes: silent }))
  assert(validSelection(['ys', 'ww'], codesOnly))
  assert(!validSelection(['ys', 'ak'], codesOnly))
  assert(validSelection(['ys', 'ak'], rule))
  assert(!hasCalendarItems({ ...prefs(), games: { ys: codesOnly } }))
  assert(hasCalendarItems({ ...prefs(), dropRules: { show: { ...silent, calendar: true } } }))
  assert(!hasCalendarItems({ ...prefs(), overrides: { event: false } }))
  assert(hasCalendarItems({ ...prefs(), overrides: { event: true } }))
})
test('per-game code setup updates only this game’s code settings after login', () => {
  assert.equal(gameCodesSetup('ys'), '/subscriptions/new?game=ys&codes=1')
  const saved = { ...rule, tasks: { weekly: 'off' }, last: 60 }
  const p = {
    ...prefs(),
    games: { ys: { ...saved } },
    dropRules: { one: { ...silent, deadline: true } },
  }
  const options = { ...silent, mode: 'first' }
  applyGameCodes(p, 'ys', options)
  assert.deepEqual(p.games.ys, { ...saved, codes: options })
  applyGameCodes(p, 'sr', options)
  assert.deepEqual(p.games.sr.types, [])
  assert.equal(p.games.sr.codes.mode, 'first')
  applyGameCodes(p, 'ak', options)
  assert.equal(p.games.ak, undefined)
  applyGameCodes(p, 'ys', silent)
  assert.deepEqual(p.games.ys, saved)
  assert.deepEqual(p.dropRules, { one: { ...silent, deadline: true } })
})
test('preview counts confirmed future milestones and respects single-item overrides and aliases', () => {
  const p = prefs()
  applyRules(p, ['ys'], rule)
  const now = Date.parse('2027-01-02T00:00:00Z')
  const list = [
    event,
    { ...event, id: 'other', game: 'ak' },
    { ...event, id: 'cancelled', cancelled: true },
    { ...event, id: 'uncertain', tentative: true },
    { ...event, id: 'live', kind: 'live', aliases: [] },
  ]
  const preview = () =>
    upcoming(list, ['ys'], rule, now, p).map(({ item, edge }) => item.id + ' ' + edge)
  assert.deepEqual(preview(), ['event end'])
  p.overrides.alias = false
  assert.deepEqual(preview(), [])
  setEventReminder(p, event, true)
  assert.deepEqual(p.overrides, {})
  setEventReminder(p, event, false)
  setEventReminder(p, list.at(-1), true)
  assert.deepEqual(preview(), ['live end'])
  assert.deepEqual(p.overrides, { event: false, live: true })
})
test('calendar clients get subscription URLs, without double encoding or an import action', () => {
  const address = 'https://games.example.com/cal/' + 'a-0_'.repeat(10) + 'xyz.ics'
  const links = calendarLinks(address)
  assert.equal(links.native, address.replace('https:', 'webcal:'))
  const google = new URL(links.google)
  const outlook = new URL(links.outlook)
  assert.equal(google.origin, 'https://calendar.google.com')
  assert.equal(google.searchParams.get('cid'), links.native)
  assert.equal(outlook.origin, 'https://outlook.live.com')
  assert.equal(outlook.searchParams.get('url'), address)
  assert.equal(outlook.searchParams.get('name'), 'Gentian')
})
test('local links are never offered to remote providers, unsafe protocols are rejected', () => {
  for (const origin of ['http://localhost:8080', 'https://127.0.0.1', 'https://[::1]:8400']) {
    const links = calendarLinks(origin + '/cal/key.ics')
    assert.equal(links.google, '')
    assert.equal(links.outlook, '')
    assert.match(links.native, /^webcal:/)
  }
  for (const invalid of [
    '',
    '/calendar',
    'https://example.org/',
    'javascript:bad.ics',
    'https://user:pw@example.com/test.ics',
  ]) {
    assert.equal(calendarLinks(invalid), undefined)
  }
})

test('adding games never edits saved subscriptions, even when login or another tab changes the draft', () => {
  const p = prefs()
  p.games.ys = { ...rule, types: [], tasks: { daily: '21:30' } }
  p.games.sr = { ...rule, types: [], codes: { ...silent, mode: 'each' } }
  const previous = structuredClone(p)
  const draft = ['ys', 'ak', 'sr']
  assert.deepEqual(newGameIds(draft, p), ['ak'])
  assert.deepEqual(newGameIds(['ys', 'sr'], p), [])
  assert.throws(() => addGames(p, draft, rule))
  assert.throws(() => addGames(p, ['ak', 'ak'], rule))
  assert.deepEqual(p, previous)
  addGames(p, ['ak'], rule)
  assert.deepEqual(p.games, { ...previous.games, ak: rule })
  assert.throws(() => addGames(p, ['ak'], { ...rule, last: 0 }))
  applyRules(p, ['ak'], { ...rule, last: 0 })
  assert.equal(p.games.ak.last, 0)
})
