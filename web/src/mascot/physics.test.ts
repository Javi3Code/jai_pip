// Unit tests for the pure physics module (PIP-06 T2, S1/S2).
// Asserts the contract behaviours only — no three.js, no DOM:
// damped settle, breathing loop, randomized blink cadence, drag impulse.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  PHYSICS,
  createPhysicsState,
  stepPhysics,
  type PointerInput,
  type PhysicsState,
} from './physics.ts';

const DT = 1 / 60;
const NO_INPUT: PointerInput = { dx: 0, dy: 0 };

/** Run `seconds` of simulation at a fixed step. */
function simulate(
  seconds: number,
  input: PointerInput | ((t: number) => PointerInput) = NO_INPUT,
  initial: PhysicsState = createPhysicsState(1),
): PhysicsState {
  const getInput = typeof input === 'function' ? input : () => input;
  let s = initial;
  const steps = Math.round(seconds / DT);
  for (let i = 0; i < steps; i++) {
    s = stepPhysics(s, getInput(i * DT), DT);
  }
  return s;
}

test('damped settle: velocity decays toward zero but never stops instantly', () => {
  let s = createPhysicsState(1);
  s = { ...s, velocity: { x: 2, y: 0, z: 0 } };
  let maxEarly = 0;
  for (let i = 0; i < 600; i++) {
    s = stepPhysics(s, NO_INPUT, DT);
    const speed = Math.hypot(s.velocity.x, s.velocity.y, s.velocity.z);
    assert.ok(
      speed > 0,
      `velocity must never reach exactly zero — no instant stop (step ${i})`,
    );
    if (i < 60) maxEarly = Math.max(maxEarly, speed);
  }
  const finalSpeed = Math.hypot(s.velocity.x, s.velocity.y, s.velocity.z);
  assert.ok(finalSpeed < 0.01, `velocity must decay toward rest, got ${finalSpeed}`);
  assert.ok(
    finalSpeed < maxEarly * 0.01,
    `inertia must decay from ${maxEarly} to ${finalSpeed}`,
  );
});

test('damped settle: a push carries motion — the ball keeps moving after release', () => {
  let s = createPhysicsState(1);
  s = { ...s, velocity: { x: 3, y: 0, z: 0 } };
  let maxDisp = 0;
  for (let i = 0; i < 30; i++) {
    s = stepPhysics(s, NO_INPUT, DT);
    maxDisp = Math.max(maxDisp, Math.abs(s.position.x));
  }
  assert.ok(
    maxDisp > 0.1,
    `the ball must carry its motion after a push, maxDisp=${maxDisp}`,
  );
});

test('damped settle: sway spring restores the ball to rest after a displacement', () => {
  let s = createPhysicsState(1);
  s = { ...s, position: { x: 0.8, y: 0, z: 0 } };
  const settled = simulate(12, NO_INPUT, s);
  assert.ok(
    Math.abs(settled.position.x) < 0.02,
    `sway must spring back to rest, x=${settled.position.x}`,
  );
  const speed = Math.hypot(
    settled.velocity.x,
    settled.velocity.y,
    settled.velocity.z,
  );
  assert.ok(speed < 0.01, `settled ball must be at rest, speed=${speed}`);
});

test('bounce: floor contact reverses vertical velocity scaled by restitution', () => {
  const dropHeight = 0.5;
  let s = createPhysicsState(1);
  s = {
    ...s,
    position: { x: 0, y: PHYSICS.restY + dropHeight, z: 0 },
    velocity: { x: 0, y: -3, z: 0 },
  };
  // Fall until the floor contact happens; remember the pre-contact velocity.
  let prevVy = s.velocity.y;
  let guard = 0;
  while (s.position.y > PHYSICS.restY && guard++ < 2000) {
    prevVy = s.velocity.y;
    s = stepPhysics(s, NO_INPUT, DT);
  }
  assert.ok(s.position.y >= PHYSICS.restY - 1e-9, 'the ball must not sink below the floor');
  assert.ok(s.velocity.y > 0, `floor contact must bounce upward, vy=${s.velocity.y}`);
  // One step of gravity can add a little to the impact speed, so allow 10% slack.
  const impactSpeed = -prevVy;
  assert.ok(
    s.velocity.y <= impactSpeed * PHYSICS.restitution * 1.1 + 1e-6,
    `bounce must lose energy (restitution ${PHYSICS.restitution}), vy=${s.velocity.y}`,
  );
  assert.ok(
    s.velocity.y >= impactSpeed * PHYSICS.restitution * 0.5,
    `bounce must keep restitution-scaled energy, vy=${s.velocity.y}`,
  );
});

test('breathing: idle amplitude oscillates within the configured bounds', () => {
  const { breathAmplitude, breathPeriodSeconds } = PHYSICS;
  const samples: number[] = [];
  let s = createPhysicsState(1);
  const steps = Math.round((breathPeriodSeconds * 1.5) / DT);
  for (let i = 0; i < steps; i++) {
    s = stepPhysics(s, NO_INPUT, DT);
    samples.push(s.breathScale);
  }
  const min = Math.min(...samples);
  const max = Math.max(...samples);
  assert.ok(
    min >= 1 - breathAmplitude - 1e-9 && max <= 1 + breathAmplitude + 1e-9,
    `breath scale must stay within 1 ± ${breathAmplitude}, got [${min}, ${max}]`,
  );
  assert.ok(
    max - min > breathAmplitude,
    `breathing must actually oscillate, range=${max - min}`,
  );
  // One full period later the phase repeats.
  const later = simulate(breathPeriodSeconds, NO_INPUT, s);
  assert.ok(
    Math.abs(later.breathScale - s.breathScale) < 1e-6,
    'breathing must repeat with the configured period',
  );
});

test('blink: cadence stays within the configured bounds', () => {
  const { blinkMinIntervalSeconds, blinkMaxIntervalSeconds, blinkDurationSeconds } =
    PHYSICS;
  let s = createPhysicsState(7);
  const intervals: number[] = [];
  let lastBlinkEnd = 0;
  let t = 0;
  const total = 60;
  while (t < total) {
    const prev = s;
    s = stepPhysics(s, NO_INPUT, DT);
    t += DT;
    const startedBlink = s.blinking && !prev.blinking;
    const endedBlink = !s.blinking && prev.blinking;
    if (startedBlink) {
      const gap = t - lastBlinkEnd;
      if (lastBlinkEnd > 0) intervals.push(gap);
      lastBlinkEnd = t + blinkDurationSeconds;
    }
    if (endedBlink) {
      assert.ok(
        Math.abs(t - lastBlinkEnd) < 3 * DT,
        `blink duration must be ${blinkDurationSeconds}s, ended at ${t}`,
      );
    }
  }
  assert.ok(intervals.length >= 5, `expected several blinks in ${total}s, got ${intervals.length}`);
  for (const gap of intervals) {
    assert.ok(
      gap >= blinkMinIntervalSeconds - 3 * DT &&
        gap <= blinkMaxIntervalSeconds + 3 * DT,
      `blink interval ${gap}s outside [${blinkMinIntervalSeconds}, ${blinkMaxIntervalSeconds}]`,
    );
  }
  // Cadence must be randomized, not a fixed period.
  const first = intervals[0];
  assert.ok(
    intervals.some((g) => Math.abs(g - first) > 0.05),
    'blink cadence must vary between blinks',
  );
});

test('drag: pointer drag imparts velocity proportional to the drag delta', () => {
  const base = createPhysicsState(1);
  const v1 = stepPhysics(base, { dx: 0.1, dy: 0 }, DT).velocity.x;
  const v2 = stepPhysics(base, { dx: 0.2, dy: 0 }, DT).velocity.x;
  assert.ok(v1 > 0, 'horizontal drag must impart horizontal velocity');
  assert.ok(
    Math.abs(v2 - 2 * v1) < 1e-9,
    `velocity must be proportional to drag delta (${v1} vs ${v2})`,
  );
  const vUp = stepPhysics(base, { dx: 0, dy: 0.2 }, DT).velocity.y;
  assert.ok(vUp > 0, 'vertical drag must impart vertical velocity');
});

test('drag: roll accumulates from carried horizontal motion', () => {
  let s = createPhysicsState(1);
  s = { ...s, velocity: { x: 2, y: 0, z: 0 } };
  const start = s.roll;
  s = simulate(0.5, NO_INPUT, s);
  assert.ok(
    Math.abs(s.roll - start) > 0.1,
    `a rolling ball must accumulate roll angle, roll=${s.roll}`,
  );
});

test('stepPhysics is pure: the input state is never mutated', () => {
  const s = createPhysicsState(3);
  const snapshot = JSON.parse(JSON.stringify(s));
  stepPhysics(s, { dx: 0.2, dy: -0.1 }, DT);
  assert.deepEqual(s, snapshot, 'stepPhysics must not mutate its input state');
});