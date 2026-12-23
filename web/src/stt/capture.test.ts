// Unit tests for the pure STT capture state machine (PIP-08 T1, S1/S4).
// Transitions only — no DOM, no fetch, no mic. The adapter modules wire the
// real getUserMedia/AudioContext/fetch side effects to these transitions.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  captureReducer,
  initialCaptureState,
  type CaptureState,
} from './capture.ts';

/** Helper: apply a sequence of actions and return the final state. */
function apply(state: CaptureState, ...actions: Parameters<typeof captureReducer>[1][]): CaptureState {
  return actions.reduce(captureReducer, state);
}

test('initial state is idle with no error', () => {
  assert.equal(initialCaptureState.status, 'idle');
  assert.equal(initialCaptureState.error, null);
});

test('press from idle starts listening', () => {
  const listening = apply(initialCaptureState, { type: 'press' });
  assert.equal(listening.status, 'listening');
  assert.equal(listening.error, null);
});

test('press while listening stops the capture and moves to capturing', () => {
  const capturing = apply(initialCaptureState, { type: 'press' }, { type: 'press' });
  assert.equal(capturing.status, 'capturing');
});

test('deliver moves capturing to delivering; success returns to idle', () => {
  const delivering = apply(
    initialCaptureState,
    { type: 'press' },
    { type: 'press' },
    { type: 'deliver' },
  );
  assert.equal(delivering.status, 'delivering');
  const idle = apply(delivering, { type: 'success' });
  assert.deepEqual(idle, initialCaptureState, 'success must return to the exact rest state');
});

test('press is ignored while capturing or delivering', () => {
  const capturing = apply(initialCaptureState, { type: 'press' }, { type: 'press' });
  assert.deepEqual(apply(capturing, { type: 'press' }), capturing);
  const delivering = apply(capturing, { type: 'deliver' });
  assert.deepEqual(apply(delivering, { type: 'press' }), delivering);
});

test('deliver is ignored outside capturing; success outside delivering is ignored', () => {
  assert.deepEqual(apply(initialCaptureState, { type: 'deliver' }), initialCaptureState);
  const listening = apply(initialCaptureState, { type: 'press' });
  assert.deepEqual(apply(listening, { type: 'deliver' }), listening);
  assert.deepEqual(apply(listening, { type: 'success' }), listening);
});

test('a mic failure while listening lands in error naming the component', () => {
  const failed = apply(initialCaptureState, { type: 'press' }, {
    type: 'failure',
    component: 'mic',
    message: 'microphone denied by the browser',
  });
  assert.equal(failed.status, 'error');
  assert.equal(failed.error?.component, 'mic');
  assert.equal(failed.error?.message, 'microphone denied by the browser');
});

test('a transport failure while delivering lands in error naming the component', () => {
  const failed = apply(
    initialCaptureState,
    { type: 'press' },
    { type: 'press' },
    { type: 'deliver' },
    { type: 'failure', component: 'stt', message: 'transport failure: could not reach /api/stt' },
  );
  assert.equal(failed.status, 'error');
  assert.equal(failed.error?.component, 'stt');
});

test('pressing the pill again from error returns to rest', () => {
  const failed = apply(initialCaptureState, { type: 'press' }, {
    type: 'failure',
    component: 'mic',
    message: 'no microphone',
  });
  const rested = apply(failed, { type: 'press' });
  assert.deepEqual(rested, initialCaptureState, 'press from error must return to the rest state');
});

test('reset from error returns to rest; reset from idle is a no-op', () => {
  const failed = apply(initialCaptureState, { type: 'press' }, {
    type: 'failure',
    component: 'stt',
    message: 'upstream down',
  });
  assert.deepEqual(apply(failed, { type: 'reset' }), initialCaptureState);
  assert.deepEqual(apply(initialCaptureState, { type: 'reset' }), initialCaptureState);
});

test('a fresh capture after an error walks the full happy path again', () => {
  const failed = apply(initialCaptureState, { type: 'press' }, {
    type: 'failure',
    component: 'mic',
    message: 'denied',
  });
  const done = apply(
    failed,
    { type: 'press' }, // error -> idle (rest)
    { type: 'press' }, // idle -> listening
    { type: 'press' }, // listening -> capturing
    { type: 'deliver' },
    { type: 'success' },
  );
  assert.deepEqual(done, initialCaptureState);
});
