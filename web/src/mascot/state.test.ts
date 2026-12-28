// Unit tests for the pure named-state module: the six contract states, the
// derivation precedence over real runtime signals, and the pose table that
// makes each state visibly distinct (design/pip-mascot.md, state table).
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  MASCOT_POSES,
  MASCOT_STATE_ANNOUNCEMENTS,
  MASCOT_STATES,
  announcementForState,
  deriveMascotState,
  poseForState,
  type MascotStateInput,
} from './state.ts';

const REST: MascotStateInput = {
  panelOpen: false,
  working: false,
  failing: false,
  listening: false,
  speaking: false,
};

test('derives each state from its runtime signal', () => {
  assert.equal(deriveMascotState(REST), 'idle');
  assert.equal(deriveMascotState({ ...REST, panelOpen: true }), 'prompt-open');
  assert.equal(deriveMascotState({ ...REST, working: true }), 'focused');
  assert.equal(deriveMascotState({ ...REST, listening: true }), 'listening');
  assert.equal(deriveMascotState({ ...REST, speaking: true }), 'speaking');
  assert.equal(deriveMascotState({ ...REST, failing: true }), 'error');
});

test('precedence: failing > listening > speaking > working > prompt-open', () => {
  const all = { panelOpen: true, working: true, failing: true, listening: true, speaking: true };
  assert.equal(deriveMascotState(all), 'error');
  assert.equal(deriveMascotState({ ...all, failing: false }), 'listening');
  assert.equal(deriveMascotState({ ...all, failing: false, listening: false }), 'speaking');
  // The agent working wins over the open panel it was submitted from.
  const working = { ...all, failing: false, listening: false, speaking: false };
  assert.equal(deriveMascotState(working), 'focused');
  assert.equal(deriveMascotState({ ...working, working: false }), 'prompt-open');
});

test('the pose table covers exactly the six named states, all distinct', () => {
  assert.deepEqual([...MASCOT_STATES].sort(), Object.keys(MASCOT_POSES).sort());
  assert.equal(MASCOT_STATES.length, 6);
  const serialized = MASCOT_STATES.map((state) => JSON.stringify(poseForState(state)));
  assert.equal(new Set(serialized).size, 6, 'two states share a pose');
});

test('contract poses: prompt-open wide mouth + 1.22x eyes; listening alert + bright mic', () => {
  const promptOpen = poseForState('prompt-open');
  assert.equal(promptOpen.eyeWiden, 1.22);
  assert.ok(promptOpen.mouthOpen > 2, `mouthOpen must be wide, got ${promptOpen.mouthOpen}`);
  assert.equal(promptOpen.ticksVisible, true);
  assert.equal(promptOpen.steadyGaze, true);
  const listening = poseForState('listening');
  assert.equal(listening.mouthOpen, promptOpen.mouthOpen);
  assert.ok(listening.eyeWiden > 1, 'listening eyes must be alert (> 1)');
  assert.ok(listening.micBoost > 1, 'listening must brighten the mic capsule bar');
  for (const state of MASCOT_STATES) {
    if (state !== 'listening') assert.equal(poseForState(state).micBoost, 1);
  }
});

test('focused hides ticks, leans and reduces breathing; speaking relaxes the eyes', () => {
  const focused = poseForState('focused');
  assert.equal(focused.ticksVisible, false);
  assert.ok(focused.lean > 0 && focused.breathScale < 1 && focused.glow > 1);
  assert.equal(focused.steadyGaze, true);
  assert.equal(poseForState('idle').ticksVisible, true);
  assert.ok(poseForState('speaking').eyeRelax < 1, 'speaking must relax the eyes');
});

test('only error shifts to warning accents and relaxes nothing but speaking', () => {
  assert.equal(poseForState('error').warn, true);
  for (const state of MASCOT_STATES) {
    if (state !== 'error') assert.equal(poseForState(state).warn, false, state);
    if (state !== 'speaking') assert.equal(poseForState(state).eyeRelax, 1, state);
  }
});

test('error reads concerned: the mouth curve turns into a frown, others smile', () => {
  assert.ok(poseForState('error').mouthCurve < 0, 'error mouth must be flat/downturned');
  for (const state of MASCOT_STATES) {
    if (state !== 'error') assert.equal(poseForState(state).mouthCurve, 1, state);
  }
});

test('every named state has one stable accessible announcement', () => {
  assert.deepEqual(
    Object.keys(MASCOT_STATE_ANNOUNCEMENTS).sort(),
    [...MASCOT_STATES].sort(),
  );
  const texts = MASCOT_STATES.map((state) => announcementForState(state));
  for (const state of MASCOT_STATES) {
    const text = announcementForState(state);
    assert.equal(typeof text, 'string');
    assert.ok(text.trim().length > 0, `${state} needs an announcement`);
    // Stable per state: a glance or tick never changes the sentence.
    assert.equal(announcementForState(state), text);
  }
  assert.equal(new Set(texts).size, 6, 'two states share an announcement');
});
