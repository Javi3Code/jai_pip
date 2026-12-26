// Unit tests for the pure juice burst machine (C4): level-up / XP-gain /
// care feedback bursts with an honest reduced-motion path.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { JUICE } from './contract.ts';
import {
  createJuiceState,
  juicePose,
  stepJuice,
  triggerJuice,
  type JuiceKind,
} from './juice.ts';

const KINDS: readonly JuiceKind[] = ['xpGain', 'care', 'levelUp'];

function durationOf(kind: JuiceKind, reduced: boolean): number {
  if (reduced) return JUICE.reducedSeconds;
  return kind === 'levelUp' ? JUICE.levelUpSeconds : JUICE.burstSeconds;
}

test('a fresh juice state is idle with a resting pose', () => {
  const state = createJuiceState();
  const pose = juicePose(state);
  assert.equal(pose.active, false);
  assert.equal(pose.glowBoost, 0);
  assert.equal(pose.ringOpacity, 0);
  assert.equal(pose.particleOpacity, 0);
  assert.equal(pose.particleSpread, 0);
});

test('a trigger starts a burst of the kind duration; a second trigger is ignored while active', () => {
  const started = triggerJuice(createJuiceState(), 'levelUp', false);
  assert.equal(juicePose(started).active, true);
  const again = triggerJuice(started, 'care', false);
  assert.equal(again, started, 'a burst in progress is never restarted');
});

test('every kind runs its full duration and returns to idle', () => {
  for (const kind of KINDS) {
    for (const reduced of [false, true]) {
      let state = triggerJuice(createJuiceState(), kind, reduced);
      const duration = durationOf(kind, reduced);
      let elapsed = 0;
      const step = 1 / 60;
      while (juicePose(state).active && elapsed < duration + 5) {
        state = stepJuice(state, step);
        elapsed += step;
      }
      assert.equal(juicePose(state).active, false, `${kind} (reduced=${reduced}) must end`);
      assert.ok(
        elapsed >= duration - 1e-9,
        `${kind} (reduced=${reduced}) must last at least its duration (ended at ${elapsed})`,
      );
      // After the burst a new trigger starts cleanly.
      const restarted = triggerJuice(state, 'xpGain', false);
      assert.equal(juicePose(restarted).active, true);
    }
  }
});

test('non-positive dt leaves the state untouched', () => {
  const state = triggerJuice(createJuiceState(), 'care', false);
  assert.equal(stepJuice(state, 0), state);
  assert.equal(stepJuice(state, -1), state);
});

test('the glow boost peaks mid-burst and is zero at the edges', () => {
  const state = triggerJuice(createJuiceState(), 'levelUp', false);
  const duration = JUICE.levelUpSeconds;
  const atStart = juicePose(state).glowBoost;
  const atMid = juicePose(stepJuice(state, duration / 2)).glowBoost;
  const atEnd = juicePose(stepJuice(state, duration / 2 + 1 / 60)).glowBoost;
  assert.equal(atStart, 0);
  assert.ok(atMid > 0 && atMid <= JUICE.glowBoost + 1e-9, 'the peak is the configured boost');
  assert.ok(atEnd < atMid, 'the glow decays after the peak');
});

test('only the level-up burst expands the ring', () => {
  for (const kind of KINDS) {
    const state = triggerJuice(createJuiceState(), kind, false);
    const pose = juicePose(state);
    if (kind === 'levelUp') {
      assert.ok(pose.ringOpacity > 0, 'level-up expands a ring');
      assert.ok(pose.ringScale >= 1);
    } else {
      assert.equal(pose.ringOpacity, 0, `${kind} has no ring`);
      assert.equal(pose.ringScale, 1);
    }
  }
});

test('the ring expands and fades across the burst', () => {
  let state = triggerJuice(createJuiceState(), 'levelUp', false);
  const first = juicePose(state);
  state = stepJuice(state, JUICE.levelUpSeconds * 0.6);
  const later = juicePose(state);
  assert.ok(later.ringScale > first.ringScale, 'the ring keeps expanding');
  assert.ok(later.ringOpacity < first.ringOpacity, 'the ring fades');
});

test('reduced motion keeps the glow pulse but drops the ring and the particles', () => {
  let state = triggerJuice(createJuiceState(), 'levelUp', true);
  // Sample mid-burst: the sine glow hump peaks there.
  state = stepJuice(state, JUICE.reducedSeconds / 2);
  const pose = juicePose(state);
  assert.equal(pose.active, true, 'the burst still happens');
  assert.ok(pose.glowBoost > 0, 'the glow pulse is kept');
  assert.equal(pose.ringOpacity, 0, 'no expanding ring under reduced motion');
  assert.equal(pose.particleOpacity, 0, 'no particles under reduced motion');
  assert.equal(pose.particleSpread, 0);
});

test('particles fly outward and fade across a normal burst', () => {
  let state = triggerJuice(createJuiceState(), 'xpGain', false);
  const first = juicePose(state);
  state = stepJuice(state, JUICE.burstSeconds * 0.5);
  const later = juicePose(state);
  assert.ok(later.particleSpread > first.particleSpread, 'particles fly outward');
  assert.ok(later.particleOpacity < first.particleOpacity, 'particles fade');
  assert.ok(later.particleSpread <= JUICE.particleDistance + 1e-9, 'flight is bounded');
});

test('a burst can be triggered again right after it ends', () => {
  let state = triggerJuice(createJuiceState(), 'care', false);
  while (juicePose(state).active) state = stepJuice(state, 1 / 30);
  const next = triggerJuice(state, 'levelUp', false);
  assert.equal(juicePose(next).active, true);
  assert.ok(juicePose(next).ringOpacity > 0, 'the new burst is the new kind');
});