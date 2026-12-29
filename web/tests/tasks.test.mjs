import assert from 'node:assert/strict'
import test from 'node:test'
import { validSelection, applyRules, hasCalendarItems } from '../src/setup.ts'
import { setTasks, cycleReset, reminderText, routineDefaults } from '../src/tasks.ts'

test('task-only subscriptions do not implicitly add events or calendar entries', () => {
  const p = { games: {}, overrides: {} }
  setTasks(p, 'next', { daily: '' })
  assert.deepEqual(p.games.next.types, [])
  assert(validSelection(['next'], p.games.next))
  assert(!hasCalendarItems(p))
  p.routine = { calendar: true }
  assert(hasCalendarItems(p))
  setTasks(p, 'next', {})
  assert.deepEqual(p.games, {})
})

test('bulk task selection keeps each game’s named tasks, custom clocks and overrides isolated', () => {
  const p = { games: {}, overrides: {} }
  setTasks(p, 'ys', { daily: '19:30', 'extra-0000000000000000': '-' })
  assert.equal(
    validSelection(['ys', 'ak'], { types: [], tasks: { 'extra-0000000000000000': '' } }),
    false,
  )
  applyRules(p, ['ys'], { types: ['event'], before: 0, last: 0 })
  assert.equal(p.games.ys.tasks.daily, '19:30')
  applyRules(p, ['ys', 'ak'], { types: [], before: 0, last: 0, tasks: { daily: '', weekly: '' } })
  assert.deepEqual(p.games.ys.tasks, { daily: '19:30', weekly: '', 'extra-0000000000000000': '-' })
  assert.deepEqual(p.games.ak.tasks, { daily: '', weekly: '' })
  p.games.ak.tasks.weekly = '6@12:00'
  assert.equal(p.games.ys.tasks.weekly, '')
  p.games.ys.types.push('event')
  setTasks(p, 'ys', {})
  assert.deepEqual(p.games.ys.types, ['event'])
})
test('weekly overrides, reminder opt-in and reset labels', () => {
  const r = routineDefaults({ daily: '19:00', weekly: '21:00', weekday: 4 })
  assert.equal(reminderText('0@18:00', true, r), '周日 18:00')
  assert.equal(reminderText('', true, r), '周四 21:00')
  assert.equal(reminderText('-', false, r), '不提醒')
  assert.equal(reminderText('', false, routineDefaults()), '不提醒')
  assert.equal(cycleReset({ days: 7, clock: '06:00', weekday: 1 }), '周一 06:00 刷新')
  assert.equal(cycleReset({ days: 2, clock: '10:00' }), '每 2 天 10:00 刷新')
})
