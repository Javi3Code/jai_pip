// Unit tests for the pure session-selector state machine (B4/B5).
// The selector lists the sessions from GET /api/sessions with their state and
// drives continue/discard; every failure path is honest — never a fake list,
// never a silent discard.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  initialSelectorState,
  selectorReducer,
  type SelectorState,
} from './selector.ts';
import type { SessionSummary } from './client.ts';

const sessA: SessionSummary = { id: 'sess-a', status: 'completed', lastCompleted: 1 };
const sessB: SessionSummary = { id: 'sess-b', status: 'running', lastCompleted: 0 };

/** Helper: apply a sequence of actions and return the final state. */
function apply(state: SelectorState, ...actions: Parameters<typeof selectorReducer>[1][]): SelectorState {
  return actions.reduce(selectorReducer, state);
}

test('initial state is closed with no sessions and no errors', () => {
  assert.equal(initialSelectorState.open, false);
  assert.equal(initialSelectorState.loading, false);
  assert.deepEqual(initialSelectorState.sessions, []);
  assert.equal(initialSelectorState.error, null);
  assert.equal(initialSelectorState.actionError, null);
  assert.equal(initialSelectorState.busyId, null);
  assert.equal(initialSelectorState.loaded, false);
});

test('open starts a fresh load and clears previous errors', () => {
  const dirty: SelectorState = {
    ...initialSelectorState,
    open: true,
    sessions: [sessA],
    error: 'old failure',
    actionError: 'old action failure',
    loaded: true,
  };
  const opened = apply(dirty, { type: 'close' }, { type: 'open' });
  assert.equal(opened.open, true);
  assert.equal(opened.loading, true);
  assert.deepEqual(opened.sessions, [], 'each open re-lists from scratch');
  assert.equal(opened.error, null);
  assert.equal(opened.actionError, null);
  assert.equal(opened.loaded, false);
});

test('open while already open is a no-op', () => {
  const open = apply(initialSelectorState, { type: 'open' });
  assert.deepEqual(apply(open, { type: 'open' }), open);
});

test('listLoaded records the sessions and stops loading', () => {
  const loaded = apply(apply(initialSelectorState, { type: 'open' }), {
    type: 'listLoaded',
    sessions: [sessA, sessB],
  });
  assert.equal(loaded.loading, false);
  assert.equal(loaded.loaded, true);
  assert.deepEqual(loaded.sessions, [sessA, sessB]);
  assert.equal(loaded.error, null);
});

test('listFailed records the honest error, clears the list and never fakes sessions', () => {
  const withList = apply(apply(initialSelectorState, { type: 'open' }), {
    type: 'listLoaded',
    sessions: [sessA],
  });
  const failed = apply(withList, { type: 'listFailed', error: 'transport failure: could not reach /api/sessions' });
  assert.equal(failed.loading, false);
  assert.equal(failed.error, 'transport failure: could not reach /api/sessions');
  assert.deepEqual(failed.sessions, [], 'a failed list never keeps stale sessions as current');
  assert.equal(failed.loaded, false);
});

test('a late list result never reopens a closed selector', () => {
  const closed = apply(initialSelectorState, { type: 'open' }, { type: 'close' });
  const late = apply(closed, { type: 'listLoaded', sessions: [sessA] });
  assert.equal(late.open, false, 'a late result updates data but never reopens');
  assert.deepEqual(late.sessions, [sessA]);
});

test('close returns to the rest state', () => {
  const busy = apply(apply(initialSelectorState, { type: 'open' }), {
    type: 'listLoaded',
    sessions: [sessA],
  });
  assert.deepEqual(apply(busy, { type: 'close' }), initialSelectorState);
  assert.deepEqual(apply(initialSelectorState, { type: 'close' }), initialSelectorState);
});

test('discardStarted only marks a known session as busy', () => {
  const open = apply(apply(initialSelectorState, { type: 'open' }), {
    type: 'listLoaded',
    sessions: [sessA],
  });
  assert.equal(apply(open, { type: 'discardStarted', id: 'sess-a' }).busyId, 'sess-a');
  assert.deepEqual(
    apply(open, { type: 'discardStarted', id: 'unknown' }),
    open,
    'an unknown session never enters the busy state',
  );
});

test('discardSucceeded removes exactly the discarded session', () => {
  const busy = apply(
    apply(apply(initialSelectorState, { type: 'open' }), {
      type: 'listLoaded',
      sessions: [sessA, sessB],
    }),
    { type: 'discardStarted', id: 'sess-a' },
  );
  const done = apply(busy, { type: 'discardSucceeded', id: 'sess-a' });
  assert.deepEqual(done.sessions, [sessB]);
  assert.equal(done.busyId, null);
  assert.equal(done.actionError, null);
});

test('discardSucceeded for a session that is not busy is ignored', () => {
  const open = apply(apply(initialSelectorState, { type: 'open' }), {
    type: 'listLoaded',
    sessions: [sessA],
  });
  assert.deepEqual(apply(open, { type: 'discardSucceeded', id: 'sess-a' }), open);
});

test('discardFailed records the honest error and clears the busy state', () => {
  const busy = apply(
    apply(apply(initialSelectorState, { type: 'open' }), {
      type: 'listLoaded',
      sessions: [sessB],
    }),
    { type: 'discardStarted', id: 'sess-b' },
  );
  const failed = apply(busy, {
    type: 'discardFailed',
    id: 'sess-b',
    error: 'discard: session still running: cancel it first',
  });
  assert.equal(failed.busyId, null);
  assert.equal(failed.actionError, 'discard: session still running: cancel it first');
  assert.deepEqual(failed.sessions, [sessB], 'a failed discard keeps the session listed');
});

test('discardFailed for a session that is not busy is ignored', () => {
  const open = apply(apply(initialSelectorState, { type: 'open' }), {
    type: 'listLoaded',
    sessions: [sessA],
  });
  assert.deepEqual(
    apply(open, { type: 'discardFailed', id: 'sess-a', error: 'x' }),
    open,
  );
});