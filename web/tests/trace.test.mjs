import { test } from 'node:test'
import assert from 'node:assert/strict'
import { retainedEvents } from '../src/admin/trace.ts'

const previous = { id: 'ak-n9117-a', method: 'ai', tentative: true }
const fallback = { id: 'ak-n9117-b', method: 'rules' }
const trace = { reads: [{ candidates: [] }], results: [previous, fallback] }

test('retained IDs distinguish previous rows from identical results and new rule matches', () => {
  assert.deepEqual(retainedEvents({ ...trace, retained: [previous.id] }), [previous])
  assert.deepEqual(retainedEvents({ ...trace, retained: [] }), [])
  assert.deepEqual(retainedEvents({ ...trace, retained: [fallback.id] }), [fallback])
})

test('older logs with zero candidates can still have a saved AI schedule', () => {
  assert.deepEqual(retainedEvents(trace), [previous])
  assert.deepEqual(retainedEvents({ ...trace, cachedPages: [1] }), [])
  assert.deepEqual(retainedEvents({ ...trace, changes: [{ event: previous.id }] }), [])
  assert.deepEqual(retainedEvents({ ...trace, results: [{ ...previous, cancelled: true }] }), [])
  for (const reads of [null, [], [{ candidates: null }], [...trace.reads, { candidates: [previous] }]]) {
    assert.deepEqual(retainedEvents({ ...trace, reads }), [])
  }
})
