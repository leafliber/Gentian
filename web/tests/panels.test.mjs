import assert from 'node:assert/strict'
import test from 'node:test'
import { canOverlay, panelFor, settingFor, settingsPath } from '../src/panels.ts'
import { calendarPage, gameSetup, gameCodesSetup, dropSetup, newSubscription } from '../src/setup.ts'

test('settings sections have their own URLs and never open in a dialog', () => {
  const routes = {
    games: '/subscriptions?tab=games',
    tasks: '/subscriptions/tasks?edit=1',
    channels: '/subscriptions?tab=channels',
    calendar: calendarPage,
    ai: '/subscriptions/ai',
    keys: '/subscriptions?tab=keys',
  }
  for (const [kind, route] of Object.entries(routes)) {
    assert.equal(settingsPath(kind), route)
    const { pathname, search } = new URL(route, 'https://example.org')
    assert.equal(settingFor(pathname, search), kind)
    assert.equal(panelFor(route), undefined)
    assert.ok(canOverlay(pathname, search))
  }
  assert.equal(settingsPath('ai', true), '/subscriptions/ai?tab=briefing')
  assert.equal(settingFor('/subscriptions/ai', '?tab=briefing'), 'ai')
  assert.equal(settingFor('/subscriptions/ai', '?example=weekly'), 'ai')
  assert.equal(settingFor('/subscriptions/tasks', '?game=ys'), 'tasks')
  assert.equal(settingFor('/subscriptions', '?tab=channels&from=alerts'), 'channels')
})

test('the dashboard, followed events and current tasks stay outside settings', () => {
  assert.equal(settingFor('/subscriptions', ''), undefined)
  assert.equal(settingFor('/subscriptions', '?tab=alerts'), undefined)
  assert.equal(settingFor('/subscriptions/tasks', ''), undefined)
  assert.equal(settingFor('/subscriptions/new', '?game=ys'), undefined)
  assert.equal(settingFor('/calendar', '?tab=games'), undefined)
})

test('only adding and editing games use the game dialog', () => {
  assert.equal(panelFor(newSubscription).title, '添加游戏')
  assert.equal(panelFor(gameSetup('ys'), {}).title, '添加游戏')
  assert.equal(panelFor(gameSetup('ys'), { ys: {} }).title, '编辑订阅')
  assert.equal(panelFor(gameSetup('ys')).search, '?game=ys')
  for (const route of [
    '/subscriptions/ai?tab=briefing',
    '/subscriptions/tasks?game=ys',
    '/subscriptions/login',
    '/subscriptions?tab=alerts',
    newSubscription + '?calendar=1',
    newSubscription + '?remind=123',
    gameCodesSetup('sr'),
    dropSetup('live-ys'),
  ])
    assert.equal(panelFor(route), undefined)
})

test('game dialogs retain browse filters and leave dedicated setup and authorization screens alone', () => {
  assert.ok(canOverlay('/calendar', '?view=timeline&game=ys'))
  assert.ok(canOverlay('/subscriptions', '?tab=alerts&filter=single'))
  assert.ok(canOverlay('/subscriptions/tasks', ''))
  assert.ok(canOverlay('/subscriptions/tasks', '?game=ys'))
  assert.ok(canOverlay('/subscriptions/ai', '?tab=briefing'))
  assert.ok(!canOverlay(newSubscription, ''))
  assert.ok(!canOverlay('/oauth/authorize', ''))
})
