/**
 * PIP physics simulation — the pure module behind the mascot's idle and
 * physics behaviour (PIP-06 T2, design/pip-mascot.md "3D and physics").
 *
 * Pure module: NO three.js imports, no DOM, no side effects. `stepPhysics`
 * is a pure function (state, pointerInput, dt) -> state; the R3F component
 * in ./Mascot.tsx wires it into the scene with useFrame.
 *
 * Contract behaviours covered here (all tunable via PHYSICS in ./contract.ts,
 * never baked):
 * - Breathing: a slow idle amplitude loop (scale/translate) while at rest.
 * - Blink: periodic eye blink on a randomized cadence.
 * - Sway / roll: the ball responds to pointer drag with sway and roll; it
 *   has mass and carries motion.
 * - Damped settle: inertia decays — a push or a roll does not stop
 *   instantly; damping brings it to rest.
 */

import { PHYSICS } from './contract.ts';

export { PHYSICS };

export interface Vec3 {
  x: number;
  y: number;
  z: number;
}

/** Per-frame pointer drag delta, in scene units (screen-space drag mapped by the view). */
export interface PointerInput {
  dx: number;
  dy: number;
}

export interface PhysicsState {
  /** Total simulated seconds since creation. */
  time: number;
  /** Ball centre position; rest is (0, restY, 0). */
  position: Vec3;
  /** Linear velocity — the carried motion (mass). */
  velocity: Vec3;
  /** Roll angle about the view axis, accumulated from carried horizontal motion. */
  roll: number;
  /** Roll angular velocity. */
  rollVelocity: number;
  /** Idle breathing scale multiplier (1 = neutral), applied by the scene. */
  breathScale: number;
  /** Idle breathing vertical lift, applied by the scene. */
  breathLift: number;
  /** Seconds until the next blink starts. */
  blinkCooldown: number;
  /** True while an eye blink is in progress. */
  blinking: boolean;
  /** Seconds elapsed in the current blink. */
  blinkPhase: number;
  /** Seeded RNG state (mulberry32) so cadence is randomised but reproducible. */
  rngState: number;
}

/**
 * Create the initial state at rest. `seed` makes the randomized blink
 * cadence reproducible (tests use fixed seeds; the scene uses a time seed).
 */
export function createPhysicsState(seed: number): PhysicsState {
  const [interval, rngState] = nextRandom(seed);
  const cooldown =
    PHYSICS.blinkMinIntervalSeconds +
    interval * (PHYSICS.blinkMaxIntervalSeconds - PHYSICS.blinkMinIntervalSeconds);
  return {
    time: 0,
    position: { x: 0, y: PHYSICS.restY, z: 0 },
    velocity: { x: 0, y: 0, z: 0 },
    roll: 0,
    rollVelocity: 0,
    breathScale: 1,
    breathLift: 0,
    blinkCooldown: cooldown,
    blinking: false,
    blinkPhase: 0,
    rngState,
  };
}

/**
 * Advance the simulation by `dt` seconds. Pure: the input state is never
 * mutated; a new state is returned.
 *
 * Order per step: drag impulse -> sway spring + damping + gravity ->
 * integrate -> floor contact (restitution bounce) -> roll from carried
 * motion -> breathing (fades out with speed) -> blink scheduler.
 */
export function stepPhysics(
  state: PhysicsState,
  input: PointerInput,
  dt: number,
): PhysicsState {
  // 1. Pointer drag imparts velocity proportional to the drag delta (mass).
  let vx = state.velocity.x + input.dx * PHYSICS.dragImpulse;
  let vy = state.velocity.y + input.dy * PHYSICS.dragImpulse;
  let vz = state.velocity.z;

  // 2. Sway spring back to rest + linear damping (inertia decay).
  const ax =
    -PHYSICS.swayStiffness * state.position.x - PHYSICS.swayDamping * vx;
  const az =
    -PHYSICS.swayStiffness * state.position.z - PHYSICS.swayDamping * vz;
  vx += ax * dt;
  vz += az * dt;
  vy -= PHYSICS.gravity * dt;

  // 3. Speed cap so a huge drag cannot fling the ball away.
  const speed = Math.hypot(vx, vy, vz);
  if (speed > PHYSICS.maxSpeed) {
    const scale = PHYSICS.maxSpeed / speed;
    vx *= scale;
    vy *= scale;
    vz *= scale;
  }

  // 4. Integrate position.
  const x = state.position.x + vx * dt;
  let y = state.position.y + vy * dt;
  const z = state.position.z + vz * dt;

  // 5. Floor contact: the feet hold the body at restY; faster impacts
  //    bounce with restitution, slow ones simply rest (damped settle).
  if (y < PHYSICS.restY) {
    y = PHYSICS.restY;
    vy = vy < -PHYSICS.bounceMinSpeed ? -vy * PHYSICS.restitution : 0;
  }

  // 6. Roll accumulates from carried horizontal motion and follows it.
  const rollTarget = vx * PHYSICS.rollGain;
  const rollVelocity =
    state.rollVelocity +
    (rollTarget - state.rollVelocity) * Math.min(1, PHYSICS.rollResponse * dt);
  const roll = state.roll + rollVelocity * dt;

  // 7. Breathing: slow idle amplitude loop, faded out while moving.
  const time = state.time + dt;
  const postSpeed = Math.hypot(vx, vy, vz);
  const restBlend = Math.max(
    0,
    1 - postSpeed / PHYSICS.restSpeedThreshold,
  );
  const breathPhase = (2 * Math.PI * time) / PHYSICS.breathPeriodSeconds;
  const breathScale =
    1 + PHYSICS.breathAmplitude * restBlend * Math.sin(breathPhase);
  const breathLift =
    PHYSICS.breathLiftAmplitude * restBlend * Math.sin(breathPhase);

  // 8. Blink scheduler: randomized cadence within the configured bounds.
  let blinkCooldown = state.blinkCooldown - dt;
  let blinking = state.blinking;
  let blinkPhase = state.blinkPhase + dt;
  let rngState = state.rngState;
  if (blinking && blinkPhase >= PHYSICS.blinkDurationSeconds) {
    blinking = false;
    blinkPhase = 0;
    const [u, next] = nextRandom(rngState);
    rngState = next;
    blinkCooldown =
      PHYSICS.blinkMinIntervalSeconds +
      u * (PHYSICS.blinkMaxIntervalSeconds - PHYSICS.blinkMinIntervalSeconds);
  } else if (!blinking && blinkCooldown <= 0) {
    blinking = true;
    blinkPhase = 0;
  }

  return {
    time,
    position: { x, y, z },
    velocity: { x: vx, y: vy, z: vz },
    roll,
    rollVelocity,
    breathScale,
    breathLift,
    blinkCooldown,
    blinking,
    blinkPhase,
    rngState,
  };
}

/**
 * mulberry32 — tiny seeded PRNG. Returns the uniform value in [0, 1) and
 * the next state, so randomness lives inside the pure state.
 */
function nextRandom(state: number): [value: number, next: number] {
  let t = (state + 0x6d2b79f5) | 0;
  let r = Math.imul(t ^ (t >>> 15), t | 1);
  r ^= r + Math.imul(r ^ (r >>> 7), r | 61);
  const value = ((r ^ (r >>> 14)) >>> 0) / 4294967296;
  return [value, t];
}