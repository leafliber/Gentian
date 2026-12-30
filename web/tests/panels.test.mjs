import assert from 'node:assert/strict'
import test from 'node:test'
import { accountPages, canOverlay, panelFor } from '../src/panels.ts'
import { calendarPage, gameSetup, gameCodesSetup, dropSetup, newSubscription } from '../src/setup.ts'

test('profile entries reuse the existing subscription URLs', () => {
  const routes = {
    channels: '/subscriptions?tab=channels',
    calendar: calendarPage,
    ai: '/subscriptions/ai',
    keys: '/subscriptions?tab=keys',
  }
  for (const [kind, route] of Object.entries(routes)) {
    assert.equal(accountPages[kind].path, route)
    assert.equal(panelFor(route).kind, kind)
  }
  assert.equal(panelFor('/subscriptions/ai?tab=briefing').search, '?tab=briefing')
})

test('game and task panels keep dedicated code, reminder and login flows on their own pages', () => {
  assert.equal(panelFor(newSubscription).title, '添加游戏')
  assert.equal(panelFor(gameSetup('ys'), {}).title, '添加游戏')
  assert.equal(panelFor(gameSetup('ys'), { ys: {} }).title, '编辑订阅')
  assert.equal(panelFor('/subscriptions/tasks?edit=1').kind, 'tasks')
  for (const route of [
    '/subscriptions/login',
    '/subscriptions?tab=alerts',
    newSubscription + '?calendar=1',
    newSubscription + '?remind=123',
    gameCodesSetup('sr'),
    dropSetup('live-ys'),
  ])
    assert.equal(panelFor(route), undefined)
})

test('panels can retain browse filters but do not overlay other drafts or authorization screens', () => {
  assert.ok(canOverlay('/calendar', '?view=timeline&game=ys'))
  assert.ok(canOverlay('/subscriptions', '?tab=alerts&filter=single'))
  assert.ok(canOverlay('/subscriptions/tasks', ''))
  assert.ok(!canOverlay('/subscriptions/tasks', '?edit=1'))
  assert.ok(!canOverlay('/subscriptions/tasks', '?game=ys'))
  assert.ok(!canOverlay('/subscriptions/ai', '?tab=briefing'))
  assert.ok(!canOverlay(newSubscription, ''))
  assert.ok(!canOverlay('/oauth/authorize', ''))
})
