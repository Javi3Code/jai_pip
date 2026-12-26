/**
 * Pure juice feedback machine (C4: glow, particles, ring feedback for
 * level-up / XP gain / care).
 *
 * Pure module: NO three.js imports, no DOM, no side effects — the same
 * pattern as ./eat.ts. `triggerJuice` starts a burst, `stepJuice` advances
 * it with an explicit `dt`, and `juicePose` derives the render scalars the
 * R3F component in ./Mascot.tsx applies in `useFrame`. Every timing and
 * intensity lives in `JUICE` in ./contract.ts.
 *
 * Phase machine:
 *
 *   idle ─triggerJuice─▶ bursting ─(duration elapsed)─▶ idle
 *
 * One burst at a time: a trigger while a burst is active is ignored (never a
 * restart that would snap the glow mid-burst). A level-up is the big burst:
 * it additionally expands a fading ring; XP gain and care are smaller
 * bursts with particles only.
 *
 * Reduced motion (`prefers-reduced-motion`): the burst keeps a short glow
 * pulse (a brightness change, not motion) and drops the ring and the
 * particles — the feedback still lands, the motion is gone.
 */

import { JUICE } from './contract.ts';

export { JUICE };

/** The feedback kinds a burst can carry. */
export type JuiceKind = 'xpGain' | 'care' | 'levelUp';

/** State of the juice machine. */
export interface JuiceState {
  /** The burst kind, or null when idle. */
  kind: JuiceKind | null;
  /** Seconds elapsed inside the current burst. */
  time: number;
  /** True when the burst degrades gracefully (prefers-reduced-motion). */
  reducedMotion: boolean;
}

/** The render scalars the scene applies for the current juice state. */
export interface JuicePose {
  /** True while a burst is in progress. */
  active: boolean;
  /** Progress 0..1 inside the burst. */
  progress: number;
  /** Additive glow boost on the accent materials (0 when idle). */
  glowBoost: number;
  /** Expanding ring scale (level-up only; 1 when idle). */
  ringScale: number;
  /** Expanding ring opacity (0 when idle or reduced motion). */
  ringOpacity: number;
  /** Particle flight distance 0..particleDistance (0 when idle/reduced). */
  particleSpread: number;
  /** Particle opacity (0 when idle or reduced motion). */
  particleOpacity: number;
}

/** The rest state: no burst running. */
export function createJuiceState(): JuiceState {
  return { kind: null, time: 0, reducedMotion: false };
}

/** Duration of the burst for a kind, in seconds. */
function burstDuration(kind: JuiceKind, reducedMotion: boolean): number {
  if (reducedMotion) return JUICE.reducedSeconds;
  return kind === 'levelUp' ? JUICE.levelUpSeconds : JUICE.burstSeconds;
}

/**
 * Begin a burst. Only starts from rest; a trigger while a burst is already
 * in progress is ignored — one burst at a time, never a mid-burst restart.
 */
export function triggerJuice(
  state: JuiceState,
  kind: JuiceKind,
  reducedMotion: boolean,
): JuiceState {
  if (state.kind !== null) return state;
  return { kind, time: 0, reducedMotion };
}

/**
 * Advance the juice machine by `dt` seconds. Pure: the input state is never
 * mutated; non-positive `dt` leaves it untouched. The burst ends (back to
 * idle) once its duration has elapsed.
 */
export function stepJuice(state: JuiceState, dt: number): JuiceState {
  if (dt <= 0 || state.kind === null) return state;
  const time = state.time + dt;
  if (time >= burstDuration(state.kind, state.reducedMotion)) {
    return { kind: null, time: 0, reducedMotion: state.reducedMotion };
  }
  return { ...state, time };
}

function easeOutCubic(t: number): number {
  const u = 1 - t;
  return 1 - u * u * u;
}

/** Derive the render pose for the current juice state. Pure. */
export function juicePose(state: JuiceState): JuicePose {
  const rest: JuicePose = {
    active: false,
    progress: 0,
    glowBoost: 0,
    ringScale: 1,
    ringOpacity: 0,
    particleSpread: 0,
    particleOpacity: 0,
  };
  if (state.kind === null) return rest;
  const duration = burstDuration(state.kind, state.reducedMotion);
  const progress = Math.min(1, Math.max(0, state.time / duration));
  // The glow pulse: a sine hump peaking mid-burst at the configured boost.
  // Reduced motion keeps this (a brightness change, not motion).
  const glowBoost = JUICE.glowBoost * Math.sin(Math.PI * progress);
  if (state.reducedMotion) {
    return { active: true, progress, glowBoost, ringScale: 1, ringOpacity: 0, particleSpread: 0, particleOpacity: 0 };
  }
  const isLevelUp = state.kind === 'levelUp';
  // The ring (level-up only): expands with an ease-out and fades to nothing.
  const ringScale = isLevelUp ? 1 + (JUICE.ringScale - 1) * easeOutCubic(progress) : 1;
  const ringOpacity = isLevelUp ? JUICE.ringOpacity * (1 - progress) : 0;
  // The particles: fly outward with an ease-out and fade.
  const particleSpread = JUICE.particleDistance * easeOutCubic(progress);
  const particleOpacity = 1 - progress;
  return { active: true, progress, glowBoost, ringScale, ringOpacity, particleSpread, particleOpacity };
}