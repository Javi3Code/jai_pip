// Unit tests for the pure gaze / attention module.
// Asserts the contract behaviours only — no three.js, no DOM: idle drift +
// micro-saccades, pointer attention with damped inertia, prompt-open hold,
// reduced-motion rest, bounds, determinism and purity.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { GAZE, createGazeState, stepGaze, type GazeInput, type GazeState } from './gaze.ts';

const DT = 1 / 60;
const IDLE: GazeInput = { pointer: { x: 0, y: 0, active: false }, open: false, reducedMotion: false };
const pointer = (x: number, y: number, active = true): GazeInput => ({
  pointer: { x, y, active },
  open: false,
  reducedMotion: false,
});

/** Run `seconds` of the gaze machine at a fixed step. */
function simulate(
  seconds: number,
  input: GazeInput | ((t: number) => GazeInput) = IDLE,
  initial: GazeState = createGazeState(1),
): GazeState {
  const getInput = typeof input === 'function' ? input : () => input;
  let s = initial;
  for (let i = 0; i < Math.round(seconds / DT); i++) s = stepGaze(s, getInput(i * DT), DT);
  return s;
}

test('idle drift: the eyes move on their own without a pointer, bounded to the visor', () => {
  let s = createGazeState(1);
  let moved = false;
  for (let i = 0; i < 120; i++) {
    s = stepGaze(s, IDLE, DT);
    assert.ok(Math.abs(s.x) <= GAZE.maxOffsetX + 1e-9, `x exceeded the bound: ${s.x}`);
    assert.ok(Math.abs(s.y) <= GAZE.maxOffsetY + 1e-9, `y exceeded the bound: ${s.y}`);
    if (s.x !== 0 || s.y !== 0) moved = true;
  }
  assert.ok(moved, 'idle eyes must drift, never stay frozen at zero');
});

test('idle micro-saccades: randomized cadence within bounds and amplitude', () => {
  let s = createGazeState(7);
  const changes: number[] = [];
  let prevX = s.saccadeX;
  let prevY = s.saccadeY;
  const capX = GAZE.saccadeAmplitude * GAZE.maxOffsetX;
  const capY = GAZE.saccadeAmplitude * GAZE.maxOffsetY;
  for (let i = 0; i < Math.round(30 / DT); i++) {
    s = stepGaze(s, IDLE, DT);
    if (s.saccadeX === prevX && s.saccadeY === prevY) continue;
    changes.push(i * DT);
    prevX = s.saccadeX;
    prevY = s.saccadeY;
    assert.ok(Math.abs(s.saccadeX) <= capX + 1e-9, `saccade x exceeded amplitude: ${s.saccadeX}`);
    assert.ok(Math.abs(s.saccadeY) <= capY + 1e-9, `saccade y exceeded amplitude: ${s.saccadeY}`);
  }
  assert.ok(changes.length >= 5, `expected several micro-saccades, got ${changes.length}`);
  const gaps = changes.slice(1).map((t, i) => t - changes[i]);
  for (const gap of gaps) {
    assert.ok(gap >= GAZE.saccadeMinIntervalSeconds - 1e-9, `saccade cadence too short: ${gap}`);
    assert.ok(gap <= GAZE.saccadeMaxIntervalSeconds + DT + 1e-9, `cadence too long: ${gap}`);
  }
  assert.ok(new Set(gaps.map((g) => g.toFixed(4))).size > 1, 'cadence must vary');
});

test('idle cadence: seeded and reproducible; different seeds differ', () => {
  const a = simulate(12, IDLE, createGazeState(42));
  const b = simulate(12, IDLE, createGazeState(42));
  const c = simulate(12, IDLE, createGazeState(99));
  assert.deepEqual(a, b, 'same seed and inputs must give the same trajectory');
  assert.notDeepEqual(a, c, 'different seeds must give different idle cadence');
});

test('pointer attention: the eyes follow the pointer across the visor in its direction', () => {
  const right = simulate(2, pointer(0.8, 0.5));
  assert.ok(right.x > 0 && right.y > 0, `pointer right/up must steer right/up: ${right.x}, ${right.y}`);
  assert.ok(Math.abs(right.x - 0.8 * GAZE.maxOffsetX) < 0.002, `x=${right.x}`);
  assert.ok(Math.abs(right.y - 0.5 * GAZE.maxOffsetY) < 0.002, `y=${right.y}`);
  const left = simulate(2, pointer(-1, -1));
  assert.ok(left.x < 0 && left.y < 0, 'pointer left/down must steer left/down');
  assert.ok(Math.abs(left.x + GAZE.maxOffsetX) < 0.002 && Math.abs(left.y + GAZE.maxOffsetY) < 0.002);
});

test('pointer bounds: extreme pointer values clamp to the visor and still steer', () => {
  const extreme = simulate(3, pointer(9, -7));
  assert.ok(Math.abs(extreme.x) <= GAZE.maxOffsetX + 1e-9, `x=${extreme.x}`);
  assert.ok(Math.abs(extreme.y) <= GAZE.maxOffsetY + 1e-9, `y=${extreme.y}`);
  assert.ok(extreme.x > 0 && extreme.y < 0, 'clamped pointer must still steer the gaze');
});

test('damped inertia: a pointer jump does not snap the eyes instantly', () => {
  const next = stepGaze(createGazeState(1), pointer(1, 1), DT);
  assert.ok(next.x > 0 && next.x < GAZE.maxOffsetX * 0.2, `gaze snapped to x=${next.x}`);
  assert.ok(next.y > 0 && next.y < GAZE.maxOffsetY * 0.2, `gaze snapped to y=${next.y}`);
  assert.ok(next.vx > 0 && next.vy > 0, 'the gaze must carry velocity, not teleport');
});

test('damped inertia: carried momentum keeps moving then damps to rest', () => {
  let s: GazeState = { ...createGazeState(1), vx: 0.8, vy: 0 };
  const zeroTarget = pointer(0, 0);
  const first = stepGaze(s, zeroTarget, DT);
  assert.ok(first.x > 0, `carried motion must keep moving the eyes, x=${first.x}`);
  assert.ok(first.vx > 0 && first.vx < 0.8, `velocity must decay, not zero out, vx=${first.vx}`);
  s = simulate(3, zeroTarget, s);
  assert.ok(Math.abs(s.x) < 0.002 && Math.hypot(s.vx, s.vy) < 0.002, 'gaze must damp to rest');
});

test('pointer release: the eyes ease back toward idle, never snap', () => {
  const held = simulate(2, pointer(1, 0));
  assert.ok(held.x > GAZE.maxOffsetX * 0.95, `pointer must hold the gaze far right: ${held.x}`);
  const released = stepGaze(held, IDLE, DT);
  assert.ok(released.x > GAZE.maxOffsetX * 0.9, `release must not snap the gaze back, x=${released.x}`);
  const rest = simulate(3, IDLE, held);
  const idleMax = (GAZE.saccadeAmplitude + GAZE.driftAmplitude) * GAZE.maxOffsetX + 0.001;
  assert.ok(Math.abs(rest.x) <= idleMax, `gaze must return to the idle region, x=${rest.x}`);
});

test('prompt open: the eyes widen and stay in place, ignoring the pointer', () => {
  const fromRest = simulate(2, { pointer: { x: 1, y: 1, active: true }, open: true, reducedMotion: false });
  assert.equal(fromRest.x, 0, 'panel open must hold the eyes in place');
  assert.equal(fromRest.y, 0, 'panel open must hold the eyes in place');
  const held = simulate(2, pointer(-1, -1));
  const closed = simulate(2, { pointer: { x: 1, y: 1, active: true }, open: true, reducedMotion: false }, held);
  assert.ok(Math.abs(closed.x) < GAZE.maxOffsetX * 0.02, `opening must ease x back: ${closed.x}`);
  assert.ok(Math.abs(closed.y) < GAZE.maxOffsetY * 0.02, `opening must ease y back: ${closed.y}`);
});

test('reduced motion: the eyes hold at rest and follow nothing', () => {
  let s: GazeState = { ...createGazeState(1), x: 0.1, y: 0.05, vx: 0.4, vy: -0.3 };
  const moving = { pointer: { x: 1, y: -1, active: true }, open: false, reducedMotion: true };
  s = stepGaze(s, moving, DT);
  assert.deepEqual({ x: s.x, y: s.y, vx: s.vx, vy: s.vy }, { x: 0, y: 0, vx: 0, vy: 0 });
  for (let i = 0; i < 120; i++) {
    s = stepGaze(s, moving, DT);
    assert.deepEqual({ x: s.x, y: s.y, vx: s.vx, vy: s.vy }, { x: 0, y: 0, vx: 0, vy: 0 });
  }
});

test('purity: never mutates its input; non-positive dt is a no-op', () => {
  const state = simulate(1, IDLE, createGazeState(3));
  const input = pointer(0.4, -0.2);
  const stateSnapshot = JSON.stringify(state);
  const inputSnapshot = JSON.stringify(input);
  stepGaze(state, input, DT);
  stepGaze(state, input, DT * 3);
  assert.equal(JSON.stringify(state), stateSnapshot, 'input state must not be mutated');
  assert.equal(JSON.stringify(input), inputSnapshot, 'input object must not be mutated');
  assert.equal(stepGaze(state, input, 0), state, 'dt=0 must return the input state');
  assert.equal(stepGaze(state, input, -0.1), state, 'negative dt must return the input state');
});

test('gaze bounds: reduced-motion release, prompt-open close and degenerate dt stay bounded', () => {
  const inBounds = (s: GazeState) =>
    Number.isFinite(s.x) &&
    Number.isFinite(s.y) &&
    Number.isFinite(s.vx) &&
    Number.isFinite(s.vy) &&
    Math.abs(s.x) <= GAZE.maxOffsetX + 1e-9 &&
    Math.abs(s.y) <= GAZE.maxOffsetY + 1e-9;

  // Degenerate dt: zero, negative and NaN are no-ops that keep the state.
  let s = createGazeState(5);
  const snapshot = JSON.stringify(s);
  for (const dt of [0, -DT, -5, Number.NaN]) {
    const next = stepGaze(s, pointer(1, 1), dt);
    assert.ok(inBounds(next), `degenerate dt must stay bounded: ${String(dt)}`);
    assert.equal(next, s, `degenerate dt must be a no-op: ${String(dt)}`);
  }
  assert.equal(JSON.stringify(s), snapshot, 'degenerate dt must not mutate the state');

  // Huge dt: the speed cap and visor clamp keep one enormous step bounded.
  s = stepGaze(s, pointer(9, -9), 1e6);
  assert.ok(inBounds(s), `huge dt must stay bounded: x=${s.x}, y=${s.y}`);
  assert.ok(s.x > 0 && s.y < 0, 'huge dt still steers in the clamped pointer direction');

  // Reduced-motion release: zeroed under reduce, then bounded as the
  // preference releases back into pointer attention and idle drift.
  const reduced: GazeInput = {
    pointer: { x: 1, y: -1, active: true },
    open: false,
    reducedMotion: true,
  };
  for (let i = 0; i < 120; i++) {
    s = stepGaze(s, reduced, DT);
    assert.ok(inBounds(s), 'reduced motion must stay bounded');
    assert.equal(s.x, 0);
    assert.equal(s.y, 0);
  }
  for (let i = 0; i < 120; i++) {
    s = stepGaze(s, pointer(Math.sin(i / 7), Math.cos(i / 9)), DT);
    assert.ok(inBounds(s), `reduced-motion release must stay bounded at step ${i}`);
  }

  // Prompt-open close: opening holds the eyes in place; closing with a
  // moving pointer re-enters attention without leaving the visor bounds.
  const open: GazeInput = {
    pointer: { x: 1, y: 1, active: true },
    open: true,
    reducedMotion: false,
  };
  for (let i = 0; i < 60; i++) {
    s = stepGaze(s, open, DT);
    assert.ok(inBounds(s), 'prompt open must stay bounded');
  }
  for (let i = 0; i < 60; i++) {
    s = stepGaze(s, pointer(-1, 1), DT);
    assert.ok(inBounds(s), `prompt-open close must stay bounded at step ${i}`);
  }

  // Chaotic 120 s stream: toggling every input while stepping at 1/60 s must
  // never escape the visor bounds or produce a non-finite gaze.
  let seed = 0x1234abcd | 0;
  const nextUnit = () => {
    seed = (Math.imul(seed, 1664525) + 1013904223) | 0;
    return (seed >>> 0) / 4294967296;
  };
  const steps = Math.round(120 / DT);
  for (let i = 0; i < steps; i++) {
    const input: GazeInput = {
      pointer: {
        x: nextUnit() * 6 - 3,
        y: nextUnit() * 6 - 3,
        active: nextUnit() > 0.25,
      },
      open: nextUnit() > 0.8,
      reducedMotion: nextUnit() > 0.9,
    };
    s = stepGaze(s, input, DT);
    assert.ok(inBounds(s), `chaotic stream left the bounds at step ${i}: x=${s.x}, y=${s.y}`);
  }
});
