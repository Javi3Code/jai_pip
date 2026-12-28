/**
 * PIP gaze / attention — the pure module behind the eyes looking alive
 * (design/pip-mascot.md "3D and physics": idle drift, micro-saccades and
 * pointer following with damped inertia).
 *
 * Pure module: NO three.js imports, no DOM, no side effects. `stepGaze` is a
 * pure function (state, input, dt) -> state wired into the eye positions in
 * `useFrame` by ./Mascot.tsx. Every tunable lives in GAZE (./contract.ts):
 * - Idle: slow drift plus seeded micro-saccades on a randomized cadence.
 * - Pointer: the eyes follow the pointer across the visor, bounded.
 * - Damped inertia: a spring-damper carries velocity and settles, no snap.
 * - Prompt-open: the eyes widen and stay in place (gaze target is rest).
 * - Reduced motion: the eyes hold at rest, zero offsets and velocity.
 *
 * Coordinates: x horizontal (+ screen-right), y vertical (+ screen-up), in
 * radians on the eye shell; the scene maps them onto the shell angles.
 */

import { GAZE } from './contract.ts';

export { GAZE };

/** The pointer's normalized viewport position: x +right, y +up, in [-1, 1]. */
export interface GazePointer {
  x: number;
  y: number;
  /** False when the pointer left the window / the window lost focus. */
  active: boolean;
}

/** Per-frame input to the gaze machine. */
export interface GazeInput {
  /** Normalized pointer position, or null when no pointer is known. */
  pointer: GazePointer | null;
  /** True while the prompt panel is open: the eyes stay in place. */
  open: boolean;
  /** True under prefers-reduced-motion: the eyes hold at rest. */
  reducedMotion: boolean;
}

/** State of the gaze machine. */
export interface GazeState {
  /** Total simulated seconds since creation. */
  time: number;
  /** Current gaze offset on the eye shell, in radians (+right / +up). */
  x: number;
  y: number;
  /** Gaze velocity — the carried inertia of the look. */
  vx: number;
  vy: number;
  /** Current idle micro-saccade target (+right / +up), in radians. */
  saccadeX: number;
  saccadeY: number;
  /** Seconds until the next idle micro-saccade is rolled. */
  saccadeCooldown: number;
  /** Seeded RNG state (mulberry32) so cadence is randomized but reproducible. */
  rngState: number;
}

/**
 * Create the initial gaze state at rest. `seed` makes the randomized
 * micro-saccade cadence reproducible (tests use fixed seeds; the scene uses a
 * time seed). The first micro-saccade is scheduled one randomized interval
 * out, so the eyes rest first, then start drifting.
 */
export function createGazeState(seed: number): GazeState {
  const [u, rngState] = nextRandom(seed);
  return {
    time: 0,
    x: 0,
    y: 0,
    vx: 0,
    vy: 0,
    saccadeX: 0,
    saccadeY: 0,
    saccadeCooldown: lerp(GAZE.saccadeMinIntervalSeconds, GAZE.saccadeMaxIntervalSeconds, u),
    rngState,
  };
}

/**
 * Advance the gaze machine by `dt` seconds. Pure: the input state is never
 * mutated; a new state is returned. Non-positive `dt` returns `state`
 * untouched. Per step: choose the target (reduced motion -> neutral;
 * prompt-open -> rest; active pointer -> clamped pointer; else idle drift +
 * micro-saccade schedule), spring-damper toward it, speed cap, integrate,
 * clamp to the visor bounds.
 */
export function stepGaze(state: GazeState, input: GazeInput, dt: number): GazeState {
  if (!(dt > 0)) return state;
  const time = state.time + dt;

  if (input.reducedMotion) {
    return {
      time,
      x: 0,
      y: 0,
      vx: 0,
      vy: 0,
      saccadeX: state.saccadeX,
      saccadeY: state.saccadeY,
      saccadeCooldown: state.saccadeCooldown,
      rngState: state.rngState,
    };
  }

  let { saccadeX, saccadeY, saccadeCooldown, rngState } = state;
  let targetX: number;
  let targetY: number;

  if (input.open) {
    // The prompt panel is open: the eyes widen and stay in place.
    targetX = 0;
    targetY = 0;
  } else if (input.pointer?.active) {
    // Pointer attention: follow the cursor across the visor, bounded.
    targetX = clamp(input.pointer.x, -1, 1) * GAZE.maxOffsetX;
    targetY = clamp(input.pointer.y, -1, 1) * GAZE.maxOffsetY;
  } else {
    // Idle: slow drift plus randomized micro-saccades on a seeded cadence.
    saccadeCooldown -= dt;
    if (saccadeCooldown <= 0) {
      const [ux, s1] = nextRandom(rngState);
      const [uy, s2] = nextRandom(s1);
      const [uc, s3] = nextRandom(s2);
      rngState = s3;
      saccadeX = (ux * 2 - 1) * GAZE.saccadeAmplitude * GAZE.maxOffsetX;
      saccadeY = (uy * 2 - 1) * GAZE.saccadeAmplitude * GAZE.maxOffsetY;
      saccadeCooldown = lerp(GAZE.saccadeMinIntervalSeconds, GAZE.saccadeMaxIntervalSeconds, uc);
    }
    const driftX = Math.sin(time * GAZE.driftRate) * GAZE.driftAmplitude * GAZE.maxOffsetX;
    const driftY =
      Math.cos(time * GAZE.driftRate + GAZE.driftVerticalPhase) *
      GAZE.driftAmplitude *
      GAZE.maxOffsetY;
    targetX = clamp(saccadeX + driftX, -GAZE.maxOffsetX, GAZE.maxOffsetX);
    targetY = clamp(saccadeY + driftY, -GAZE.maxOffsetY, GAZE.maxOffsetY);
  }

  // Damped spring toward the target: the eyes carry momentum and settle.
  const ax = GAZE.springStiffness * (targetX - state.x) - GAZE.damping * state.vx;
  const ay = GAZE.springStiffness * (targetY - state.y) - GAZE.damping * state.vy;
  let vx = state.vx + ax * dt;
  let vy = state.vy + ay * dt;
  const speed = Math.hypot(vx, vy);
  if (speed > GAZE.maxVelocity) {
    vx *= GAZE.maxVelocity / speed;
    vy *= GAZE.maxVelocity / speed;
  }

  // Integrate and clamp to the visor bounds; a bound hit kills that axis' velocity.
  let x = state.x + vx * dt;
  let y = state.y + vy * dt;
  if (Math.abs(x) >= GAZE.maxOffsetX) {
    x = Math.sign(x) * GAZE.maxOffsetX;
    vx = 0;
  }
  if (Math.abs(y) >= GAZE.maxOffsetY) {
    y = Math.sign(y) * GAZE.maxOffsetY;
    vy = 0;
  }

  return { time, x, y, vx, vy, saccadeX, saccadeY, saccadeCooldown, rngState };
}

/** Clamp `value` to `[lo, hi]`. */
function clamp(value: number, lo: number, hi: number): number {
  return Math.min(hi, Math.max(lo, value));
}

/** Linear interpolation between `a` and `b` by `t` in [0, 1]. */
function lerp(a: number, b: number, t: number): number {
  return a + (b - a) * t;
}

/** mulberry32 — seeded PRNG returning [uniform in [0, 1), next state]. */
function nextRandom(state: number): [number, number] {
  let t = (state + 0x6d2b79f5) | 0;
  let r = Math.imul(t ^ (t >>> 15), t | 1);
  r ^= r + Math.imul(r ^ (r >>> 7), r | 61);
  return [((r ^ (r >>> 14)) >>> 0) / 4294967296, t];
}
