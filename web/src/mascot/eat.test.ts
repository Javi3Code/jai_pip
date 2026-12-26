// Unit tests for the pure eat-the-prompt animation module.
// Asserts the state machine only — no three.js, no DOM: phase order,
// chew count, monotonic absorb, mouth bounds, swallow squash,
// reduced-motion degradation and purity.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { EAT } from './contract.ts';
import {
  createEatState,
  eatPose,
  startEating,
  stepEat,
  type EatPhase,
  type EatState,
} from './eat.ts';

const DT = 1 / 60;

/** Run the eat machine until `done` (or the guard trips); record phases. */
function runToDone(initial: EatState, guardSteps = 2000): {
  state: EatState;
  phases: EatPhase[];
  steps: number;
} {
  let s = initial;
  const phases: EatPhase[] = [s.phase];
  let steps = 0;
  while (s.phase !== 'done' && steps++ < guardSteps) {
    s = stepEat(s, DT);
    if (s.phase !== phases[phases.length - 1]) phases.push(s.phase);
  }
  return { state: s, phases, steps };
}

test('idle pose is the rest pose: mouth closed to the smile, nothing absorbed', () => {
  const pose = eatPose(createEatState());
  assert.equal(pose.active, false);
  assert.equal(pose.finished, false);
  assert.equal(pose.mouthOpen, 1);
  assert.equal(pose.absorb, 0);
  assert.equal(pose.squashY, 1);
  assert.equal(pose.squashXZ, 1);
});

test('startEating begins anticipation from rest and is ignored while an eat runs', () => {
  const started = startEating(createEatState(), false);
  assert.equal(started.phase, 'anticipate');
  assert.equal(started.phaseTime, 0);

  // A second trigger while the eat is in progress must not restart it.
  const mid = stepEat(started, 0.1);
  const again = startEating(mid, false);
  assert.equal(again.phase, 'anticipate');
  assert.equal(again.phaseTime, mid.phaseTime);
});

test('a full eat runs anticipate -> chomp -> swallow -> done in order', () => {
  const { state, phases, steps } = runToDone(startEating(createEatState(), false));
  assert.deepEqual(phases, ['anticipate', 'chomp', 'swallow', 'done']);
  assert.equal(state.phase, 'done');
  assert.ok(steps > 0, 'the eat must take some time, not finish instantly');

  const total =
    EAT.anticipateSeconds + EAT.chewCount * EAT.chewSeconds + EAT.swallowSeconds;
  assert.ok(
    steps * DT <= total + 4 * DT,
    `eat must finish near its configured duration (${total}s), took ${steps * DT}s`,
  );

  // After done the pose is the rest pose again and the eat is finished.
  const pose = eatPose(state);
  assert.equal(pose.finished, true);
  assert.equal(pose.active, false);
  assert.equal(pose.mouthOpen, 1);
  assert.equal(pose.absorb, 0);
  assert.equal(pose.squashY, 1);
  assert.equal(pose.squashXZ, 1);
});

test('chomp chews the configured number of times and absorb ramps to 1', () => {
  let s = startEating(createEatState(), false);
  // Step through anticipation into chomp.
  while (s.phase === 'anticipate') s = stepEat(s, DT);
  assert.equal(s.phase, 'chomp');

  let lastAbsorb = -1;
  let mouthMax = 0;
  let mouthMin = Number.POSITIVE_INFINITY;
  let troughs = 0;
  let prevMouth = Number.NaN;
  let prevDelta = 0;
  while (s.phase === 'chomp') {
    const pose = eatPose(s);
    assert.ok(
      pose.absorb >= lastAbsorb - 1e-9,
      `absorb must be monotonic during chomp (${lastAbsorb} -> ${pose.absorb})`,
    );
    lastAbsorb = pose.absorb;
    mouthMax = Math.max(mouthMax, pose.mouthOpen);
    mouthMin = Math.min(mouthMin, pose.mouthOpen);
    const delta = pose.mouthOpen - prevMouth;
    // A trough is one chew: the mouth closes then opens again.
    if (Number.isFinite(prevMouth) && prevDelta < 0 && delta >= 0) troughs++;
    prevDelta = delta;
    prevMouth = pose.mouthOpen;
    s = stepEat(s, DT);
  }
  assert.ok(lastAbsorb >= 1 - 1e-9, `absorb must reach 1 by the end of chomp, got ${lastAbsorb}`);
  assert.ok(
    mouthMax > mouthMin + 0.1,
    `the mouth must open and close while chewing, range=[${mouthMin}, ${mouthMax}]`,
  );
  // Each chew is one open-close cycle: count the troughs (closes).
  assert.equal(
    troughs,
    EAT.chewCount,
    `expected ${EAT.chewCount} chew cycles, saw ${troughs} troughs`,
  );
});

test('mouthOpen stays within [1, mouthOpenWide] for the whole run', () => {
  let s = startEating(createEatState(), false);
  let guard = 0;
  while (s.phase !== 'done' && guard++ < 2000) {
    const pose = eatPose(s);
    assert.ok(
      pose.mouthOpen >= 1 - 1e-9 && pose.mouthOpen <= EAT.mouthOpenWide + 1e-9,
      `mouthOpen ${pose.mouthOpen} outside [1, ${EAT.mouthOpenWide}] in phase ${s.phase}`,
    );
    s = stepEat(s, DT);
  }
});

test('swallow closes the mouth from wide and squashes once, settling at rest', () => {
  let s = startEating(createEatState(), false);
  while (s.phase !== 'swallow') s = stepEat(s, DT);

  const startPose = eatPose(s);
  assert.equal(startPose.absorb, 1, 'the prompt is fully absorbed before the swallow');
  assert.ok(startPose.mouthOpen > 2, `swallow starts wide open, got ${startPose.mouthOpen}`);

  let minSquashY = Number.POSITIVE_INFINITY;
  let guard = 0;
  while (s.phase === 'swallow' && guard++ < 500) {
    const pose = eatPose(s);
    minSquashY = Math.min(minSquashY, pose.squashY);
    assert.ok(
      pose.squashXZ >= 1 - 1e-9,
      `horizontal squash must not invert (squashXZ=${pose.squashXZ})`,
    );
    s = stepEat(s, DT);
  }
  assert.ok(minSquashY < 1 - 1e-3, `the swallow gulp must squash vertically, min=${minSquashY}`);
  const endPose = eatPose(s);
  assert.equal(endPose.finished, true);
  assert.equal(endPose.squashY, 1);
  assert.equal(endPose.squashXZ, 1);
  assert.equal(endPose.mouthOpen, 1);
});

test('reduced motion skips the chomp and still finishes with absorb 1', () => {
  const normal = runToDone(startEating(createEatState(), false));
  const reduced = runToDone(startEating(createEatState(), true));

  assert.deepEqual(reduced.phases, ['anticipate', 'swallow', 'done']);
  assert.ok(
    reduced.steps < normal.steps,
    `reduced motion must be quicker (${reduced.steps} vs ${normal.steps} steps)`,
  );
  assert.equal(eatPose(reduced.state).finished, true);

  // Absorb still ramps to 1 during the reduced swallow.
  let s = startEating(createEatState(), true);
  while (s.phase !== 'swallow') s = stepEat(s, DT);
  let maxAbsorb = 0;
  let guard = 0;
  while (s.phase === 'swallow' && guard++ < 500) {
    maxAbsorb = Math.max(maxAbsorb, eatPose(s).absorb);
    s = stepEat(s, DT);
  }
  assert.ok(maxAbsorb >= 1 - 1e-9, `reduced motion must still absorb the prompt, got ${maxAbsorb}`);
});

test('stepEat is pure: the input state is never mutated', () => {
  const s = startEating(createEatState(), false);
  const snapshot = JSON.parse(JSON.stringify(s));
  stepEat(s, DT);
  stepEat(s, 0.5);
  assert.deepEqual(s, snapshot, 'stepEat must not mutate its input state');
});

test('stepEat with non-positive dt does not advance the machine', () => {
  const s = startEating(createEatState(), false);
  assert.deepEqual(stepEat(s, 0), s);
  assert.deepEqual(stepEat(s, -0.1), s);
});

test('startEating from done restarts the eat', () => {
  const { state } = runToDone(startEating(createEatState(), false));
  const restarted = startEating(state, false);
  assert.equal(restarted.phase, 'anticipate');
  assert.equal(restarted.phaseTime, 0);
  assert.equal(eatPose(restarted).finished, false);
});