import test from 'node:test'
import assert from 'node:assert/strict'
import { codePath, codeState, emptyCodes, gameCodeSummary, sourceLabel } from '../src/codes.ts'
import { follows, inCalendar } from '../src/personal.ts'
import {
  applyGameCodes,
  applyRules,
  gameCodesSetup,
  hasCalendarItems,
  validSelection,
} from '../src/setup.ts'
import { emptyGameRule, mergeGame, reminderPlan } from '../src/subscriptions.ts'
import { setTasks } from '../src/tasks.ts'

const each = { ...emptyCodes(), mode: 'each' }
const deadline = { ...emptyCodes(), deadline: true, calendar: true }
const now = Date.parse('2026-12-30T08:00:00Z')
const event = {
  id: 'gift',
  game: 'ys',
  kind: 'code',
  codeCategory: 'welfare',
  start: '',
  end: '2026-12-30T13:00:00Z',
}
const gift = {
  anchor: now / 1000,
  codes: [{ id: 'id1' }],
  category: 'welfare',
  sources: [{ community: true }],
}

test('each code category has one route and preference shared by official and community sources', () => {
  const p = { games: {}, overrides: {} }
  for (const [category, key] of [
    ['live', 'codes'],
    ['permanent', 'permanent'],
    ['welfare', 'welfare'],
  ]) {
    applyGameCodes(p, 'ys', each, category)
    assert.deepEqual(p.games.ys[key], each)
    assert.equal(
      gameCodesSetup('ys', category),
      '/subscriptions/new?game=ys&codes=' + (category === 'live' ? '1' : category),
    )
    assert.equal(codePath(category), category === 'live' ? '/codes' : '/codes?category=' + category)
  }
  assert.match(gameCodeSummary(p.games.ys), /前瞻兑换码.*常驻兑换码.*活动福利码/)
  assert.doesNotMatch(JSON.stringify(p), /community|official/)
  applyGameCodes(p, 'ys', emptyCodes(), 'permanent')
  assert.deepEqual(p.games.ys, { ...emptyGameRule(), codes: each, welfare: each })
  applyGameCodes(p, 'ys', emptyCodes(), 'live')
  setTasks(p, 'ys', {})
  assert.deepEqual(p.games.ys, { ...emptyGameRule(), welfare: each })
  applyGameCodes(p, 'ys', emptyCodes(), 'welfare')
  assert.deepEqual(p.games, {})
})
test('a live subscription cannot enable welfare alarms or calendar entries', () => {
  const p = { games: { ys: { ...emptyGameRule(), codes: deadline } }, overrides: {} }
  assert(!follows(event, p))
  assert(!inCalendar(event, p))
  assert.equal(reminderPlan(event, p, now, gift, {}).at, 0)
  applyGameCodes(p, 'ys', deadline, 'welfare')
  applyGameCodes(p, 'ys', emptyCodes())
  assert(follows(event, p))
  assert(inCalendar(event, p))
  assert(hasCalendarItems(p))
  assert(!follows({ ...event, codeCategory: undefined }, p))
  assert.equal(
    reminderPlan(event, p, now, { ...gift, end: event.end }, {}).at,
    Date.parse(event.end) - 3600000,
  )
})
test('reward-only subscriptions support all games and merge independently', () => {
  const base = emptyGameRule()
  const p = { games: {}, overrides: {} }
  const rule = { ...base, permanent: each, welfare: emptyCodes(), codes: emptyCodes() }
  assert(validSelection(['ak', 'ys'], rule))
  applyRules(p, ['ak', 'ys'], rule)
  assert.deepEqual(p.games.ak, { ...base, permanent: each })
  p.games.ak.permanent.mode = 'off'
  assert.equal(p.games.ys.permanent.mode, 'each')
  const latest = { ...base, welfare: deadline }
  const merged = mergeGame(base, rule, latest)
  assert.deepEqual(merged.conflicts, [])
  assert.deepEqual(merged.rule, { ...base, permanent: each, welfare: deadline })
})
test('source labels and timeouts distinguish rewards from livestreams', () => {
  const later = now + 31 * 86400000
  assert.equal(codeState(gift, later), '时效未知')
  assert.equal(codeState({ ...gift, checked: later / 1000 }, later), '已公布')
  assert.equal(codeState({ ...gift, category: 'permanent' }, later), '已公布')
  assert.equal(sourceLabel(gift), '社区整理')
  assert.equal(sourceLabel({ ...gift, sources: [{}, ...gift.sources] }), '官方与社区')
  assert.match(sourceLabel({ ...gift, sources: [{}] }), /官方/)
})
