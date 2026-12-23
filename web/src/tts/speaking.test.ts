// Unit test for the pure TTS speaking-state machine (PIP-09 T1, S1/S2).
// Asserts state transitions only — no DOM, no fetch, no audio device.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  initialSpeakingState,
  speakingReducer,
  type SpeakingState,
} from './speaking.ts';

/** Helper: apply a sequence of actions and return the final state. */
function apply(
  state: SpeakingState,
  ...actions: Parameters<typeof speakingReducer>[1][]
): SpeakingState {
  return actions.reduce(speakingReducer, state);
}

test('initial state: TTS off, idle, no utterance', () => {
  assert.equal(initialSpeakingState.mode, 'off');
  assert.equal(initialSpeakingState.phase, 'idle');
  assert.equal(initialSpeakingState.durationMs, null);
  assert.equal(initialSpeakingState.startedAtMs, null);
});

test('toggleMode switches speak mode on and off', () => {
  const on = apply(initialSpeakingState, { type: 'toggleMode' });
  assert.equal(on.mode, 'on');
  assert.equal(on.phase, 'idle');

  const off = apply(on, { type: 'toggleMode' });
  assert.deepEqual(off, initialSpeakingState, 'toggling off returns to rest');
});

test('beginSpeaking only starts when TTS mode is on', () => {
  // Mode off: a response is never spoken.
  assert.deepEqual(
    apply(initialSpeakingState, {
      type: 'beginSpeaking',
      durationMs: 1200,
      startedAtMs: 100,
    }),
    initialSpeakingState,
  );

  const on = apply(initialSpeakingState, { type: 'toggleMode' });
  const speaking = apply(on, {
    type: 'beginSpeaking',
    durationMs: 1200,
    startedAtMs: 100,
  });
  assert.equal(speaking.phase, 'speaking');
  assert.equal(speaking.durationMs, 1200);
  assert.equal(speaking.startedAtMs, 100);
  assert.equal(speaking.mode, 'on');
});

test('beginSpeaking ignores a non-positive or non-finite duration (no fake rhythm)', () => {
  const on = apply(initialSpeakingState, { type: 'toggleMode' });
  for (const durationMs of [0, -100, NaN, Infinity]) {
    assert.deepEqual(
      apply(on, { type: 'beginSpeaking', durationMs, startedAtMs: 50 }),
      on,
      `duration ${durationMs} must not start the speaking state`,
    );
  }
});

test('a new utterance replaces one in flight', () => {
  const speaking = apply(
    initialSpeakingState,
    { type: 'toggleMode' },
    { type: 'beginSpeaking', durationMs: 1000, startedAtMs: 10 },
  );
  const replaced = apply(speaking, {
    type: 'beginSpeaking',
    durationMs: 2500,
    startedAtMs: 900,
  });
  assert.equal(replaced.phase, 'speaking');
  assert.equal(replaced.durationMs, 2500);
  assert.equal(replaced.startedAtMs, 900);
});

test('endSpeaking returns to idle and clears the utterance, keeping the mode', () => {
  const speaking = apply(
    initialSpeakingState,
    { type: 'toggleMode' },
    { type: 'beginSpeaking', durationMs: 1000, startedAtMs: 10 },
  );
  const idle = apply(speaking, { type: 'endSpeaking' });
  assert.equal(idle.phase, 'idle');
  assert.equal(idle.durationMs, null);
  assert.equal(idle.startedAtMs, null);
  assert.equal(idle.mode, 'on', 'ending speech keeps TTS mode on');

  // Ending while idle is a no-op.
  assert.deepEqual(apply(idle, { type: 'endSpeaking' }), idle);
});

test('toggling TTS off while speaking stops the utterance and returns to rest', () => {
  const speaking = apply(
    initialSpeakingState,
    { type: 'toggleMode' },
    { type: 'beginSpeaking', durationMs: 1000, startedAtMs: 10 },
  );
  const off = apply(speaking, { type: 'toggleMode' });
  assert.equal(off.mode, 'off');
  assert.equal(off.phase, 'idle');
  assert.equal(off.durationMs, null);
  assert.equal(off.startedAtMs, null);
});

test('stopSpeaking stops an utterance in flight; idle is untouched', () => {
  const speaking = apply(
    initialSpeakingState,
    { type: 'toggleMode' },
    { type: 'beginSpeaking', durationMs: 1000, startedAtMs: 10 },
  );
  const stopped = apply(speaking, { type: 'stopSpeaking' });
  assert.equal(stopped.phase, 'idle');
  assert.equal(stopped.mode, 'on');
  assert.deepEqual(apply(stopped, { type: 'stopSpeaking' }), stopped);
});