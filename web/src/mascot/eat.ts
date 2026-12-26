/**
 * Pure eat-the-prompt animation machine (spec S3: «el comerse el prompt
 * cuando vamos a enviar realista» — the ball EATS the prompt when it is
 * sent).
 *
 * Pure module: NO three.js imports, no DOM, no side effects — the same
 * pattern as ./physics.ts. `stepEat` is a pure function (state, dt) ->
 * state; the R3F component in ./Mascot.tsx steps it in `useFrame` and
 * applies the derived pose (mouth target, absorb progress, squash) to the
 * scene. Every timing lives in `EAT` in ./contract.ts, never baked here.
 *
 * Phase machine:
 *
 *   idle ─startEating─▶ anticipate ─▶ chomp ─▶ swallow ─▶ done
 *                        (reduced motion: anticipate ─▶ swallow)
 *
 * - `anticipate`: the mouth eases wide open — the ball sees the prompt and
 *   opens up for it.
 * - `chomp`: `chewCount` open-close chews while the prompt is absorbed
 *   (`absorb` ramps 0 → 1 monotonically across the phase).
 * - `swallow`: the gulp — the mouth closes from wide and the body squashes
 *   once vertically, settling back at rest.
 * - `done`: terminal rest pose; `startEating` may run the eat again.
 *
 * Cosmetic feedback ONLY: the machine never reports or influences whether
 * the prompt was actually sent — the send flow (./../prompt/submit.ts) and
 * its honest result handling are untouched by this module.
 *
 * Reduced motion (`prefers-reduced-motion`): the chomp is skipped and the
 * swallow shortened — the prompt is still absorbed and the eat still
 * finishes, but without the chew cycles or the squash.
 */

import { EAT } from './contract.ts';

export { EAT };

/** Phases of the eat-the-prompt animation. */
export type EatPhase = 'idle' | 'anticipate' | 'chomp' | 'swallow' | 'done';

/** State of the eat machine. */
export interface EatState {
  /** Current phase. */
  phase: EatPhase;
  /** Seconds elapsed inside the current phase. */
  phaseTime: number;
  /** Chews completed so far (chomp phase). */
  chews: number;
  /** True when the eat degrades gracefully (prefers-reduced-motion). */
  reducedMotion: boolean;
}

/** The pose the scene applies for the current eat state. */
export interface EatPose {
  /** True while an eat is in progress (anticipate | chomp | swallow). */
  active: boolean;
  /** True once the eat completed (done). */
  finished: boolean;
  /** Progress 0..1 inside the current phase. */
  progress: number;
  /** Mouth scale target; 1 = the resting smile. */
  mouthOpen: number;
  /** How much of the prompt has been absorbed into the mouth, 0..1. */
  absorb: number;
  /** Vertical scale multiplier (1 = neutral); the swallow gulp dips below. */
  squashY: number;
  /** Horizontal scale multiplier (1 = neutral); the gulp bulges above. */
  squashXZ: number;
}

/** The rest state: no eat running. */
export function createEatState(): EatState {
  return { phase: 'idle', phaseTime: 0, chews: 0, reducedMotion: false };
}

/**
 * Begin an eat. Only starts from rest (`idle` or `done`); a trigger while
 * an eat is already in progress is ignored — one eat at a time, never a
 * restart that would snap the mouth mid-chew.
 */
export function startEating(state: EatState, reducedMotion: boolean): EatState {
  if (state.phase !== 'idle' && state.phase !== 'done') return state;
  return { phase: 'anticipate', phaseTime: 0, chews: 0, reducedMotion };
}

/** Duration of the current phase, in seconds. */
function phaseDuration(state: EatState): number {
  switch (state.phase) {
    case 'anticipate':
      return state.reducedMotion ? EAT.reducedAnticipateSeconds : EAT.anticipateSeconds;
    case 'chomp':
      return EAT.chewCount * EAT.chewSeconds;
    case 'swallow':
      return state.reducedMotion ? EAT.reducedSwallowSeconds : EAT.swallowSeconds;
    default:
      return 0;
  }
}

function easeOutCubic(t: number): number {
  const u = 1 - t;
  return 1 - u * u * u;
}

function easeInOut(t: number): number {
  return t * t * (3 - 2 * t);
}

function clamp01(v: number): number {
  return Math.min(1, Math.max(0, v));
}

/**
 * Advance the eat machine by `dt` seconds. Pure: the input state is never
 * mutated. Non-positive `dt` leaves the state untouched.
 */
export function stepEat(state: EatState, dt: number): EatState {
  if (dt <= 0) return state;
  switch (state.phase) {
    case 'idle':
    case 'done':
      return state;
    case 'anticipate': {
      const phaseTime = state.phaseTime + dt;
      if (phaseTime < phaseDuration(state)) {
        return { ...state, phaseTime };
      }
      // Reduced motion skips the chews: straight into the (short) swallow.
      const next: EatPhase = state.reducedMotion ? 'swallow' : 'chomp';
      return { ...state, phase: next, phaseTime: phaseTime - phaseDuration(state), chews: 0 };
    }
    case 'chomp': {
      const phaseTime = state.phaseTime + dt;
      if (phaseTime < phaseDuration(state)) {
        return { ...state, phaseTime, chews: Math.floor(phaseTime / EAT.chewSeconds) };
      }
      return { ...state, phase: 'swallow', phaseTime: phaseTime - phaseDuration(state), chews: 0 };
    }
    case 'swallow': {
      const phaseTime = state.phaseTime + dt;
      if (phaseTime < phaseDuration(state)) {
        return { ...state, phaseTime };
      }
      return { ...state, phase: 'done', phaseTime: 0 };
    }
  }
}

/** Derive the render pose for the current eat state. Pure. */
export function eatPose(state: EatState): EatPose {
  const rest: EatPose = {
    active: false,
    finished: false,
    progress: 0,
    mouthOpen: 1,
    absorb: 0,
    squashY: 1,
    squashXZ: 1,
  };
  switch (state.phase) {
    case 'idle':
      return rest;
    case 'done':
      return { ...rest, finished: true };
    case 'anticipate': {
      const duration = phaseDuration(state);
      const progress = clamp01(state.phaseTime / duration);
      return {
        active: true,
        finished: false,
        progress,
        mouthOpen: 1 + (EAT.mouthOpenWide - 1) * easeOutCubic(progress),
        absorb: 0,
        squashY: 1,
        squashXZ: 1,
      };
    }
    case 'chomp': {
      const duration = phaseDuration(state);
      const progress = clamp01(state.phaseTime / duration);
      // One open-close cycle per chew: wide at the top, chew target at the
      // bottom, cosine-smoothed so the chew reads as a bite, not a flap.
      const chewPhase = (state.phaseTime / EAT.chewSeconds) % 1;
      const mouthOpen =
        EAT.mouthOpenChew +
        (EAT.mouthOpenWide - EAT.mouthOpenChew) * (0.5 + 0.5 * Math.cos(2 * Math.PI * chewPhase));
      return {
        active: true,
        finished: false,
        progress,
        mouthOpen,
        absorb: progress,
        squashY: 1,
        squashXZ: 1,
      };
    }
    case 'swallow': {
      const duration = phaseDuration(state);
      const progress = clamp01(state.phaseTime / duration);
      const close = easeInOut(progress);
      // The gulp: the mouth closes from wide while the body squashes once
      // vertically and settles back. Reduced motion keeps the absorb but
      // drops the squash and the wide open-close.
      const squash = state.reducedMotion
        ? 0
        : EAT.swallowSquash * Math.sin(Math.PI * progress);
      const mouthOpen = state.reducedMotion
        ? 1 + (EAT.mouthOpenWide - 1) * 0.4 * (1 - close)
        : EAT.mouthOpenWide * (1 - close) + 1 * close;
      // Reduced motion has no chomp, so the draw-in happens here: the orb
      // is fully absorbed at 90% of the swallow, before the settle ends.
      const absorb = state.reducedMotion ? clamp01(progress / 0.9) : 1;
      return {
        active: true,
        finished: false,
        progress,
        mouthOpen,
        absorb,
        squashY: 1 - squash,
        squashXZ: 1 + squash * 0.7,
      };
    }
  }
}