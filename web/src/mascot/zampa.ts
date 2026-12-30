/**
 * Pure "zampa" eating-effect state machine (spec S2): «necesitamos un efecto
 * de que la pantalla se redimensiona poco a poco en pequeños hasta que será
 * zampa de la boca exageradamente y se come el frente».
 *
 * Pure module: NO three.js, no DOM, no side effects (the same pattern as
 * ./eat.ts and ./physics.ts). `stepZampa` is a pure function (state, dt) ->
 * state; the app steps it every animation frame and applies its pose:
 *
 *   shrink  — the pet window (Electron) or the stage (browser, CSS transform
 *             scale) shrinks in `ZAMPA.steps` small visible monotonic steps
 *             toward the mouth anchor while the mouth opens exaggeratedly.
 *   swallow — the mouth is at its widest, the front end (ledger/chat) is
 *             drawn into the mouth and swallowed (`swallow` 0 -> 1) and the
 *             mouth closes over it.
 *   restore — the window/stage grows back in small steps to full size and
 *             the swallowed content returns.
 *   done    — terminal rest pose; `startZampa` may run the effect again.
 *
 * Reduced motion (`prefers-reduced-motion`): the machine enters `notice`
 * instead — no resize, no scale motion, no swallow animation; `indicator` is
 * true for a brief honest notice (`ZAMPA.reducedNoticeSeconds`).
 *
 * Cosmetic feedback ONLY, like ./eat.ts: the send flow and its honest result
 * are untouched by this machine.
 */

import { ZAMPA } from './contract.ts';

export { ZAMPA };

/** Phases of the zampa effect. */
export type ZampaPhase = 'idle' | 'shrink' | 'swallow' | 'restore' | 'notice' | 'done';

/** State of the zampa machine. */
export interface ZampaState {
  phase: ZampaPhase;
  /** Seconds elapsed inside the current phase. */
  phaseTime: number;
  /** True when the effect degrades to the honest notice (reduced motion). */
  reducedMotion: boolean;
}

/** The pose the surface applies for the current zampa state. */
export interface ZampaPose {
  /** True while the effect is running (shrink | swallow | restore | notice). */
  active: boolean;
  /** True once the effect completed (done). */
  finished: boolean;
  /** Progress 0..1 inside the current phase. */
  progress: number;
  /** Current step index inside the phase (0..steps). */
  step: number;
  /** Total number of shrink steps (ZAMPA.steps). */
  steps: number;
  /** Window/stage scale: 1 at rest, down to ZAMPA.minScale, back to 1. */
  scale: number;
  /** Mouth scale target: 1 at rest, up to ZAMPA.mouthOpenWide while eating. */
  mouthOpen: number;
  /** How much of the front end has been drawn into the mouth, 0..1. */
  swallow: number;
  /** True while the reduced-motion honest indicator should show. */
  indicator: boolean;
}

/** The rest state: no zampa running. */
export function createZampaState(): ZampaState {
  return { phase: 'idle', phaseTime: 0, reducedMotion: false };
}

/**
 * Begin the effect. Only starts from rest (`idle` or `done`); a trigger while
 * the effect is already running is ignored — one zampa at a time, never a
 * restart that would snap the window mid-shrink.
 */
export function startZampa(state: ZampaState, reducedMotion: boolean): ZampaState {
  if (state.phase !== 'idle' && state.phase !== 'done') return state;
  return { phase: reducedMotion ? 'notice' : 'shrink', phaseTime: 0, reducedMotion };
}

/** Duration of the current phase, in seconds. */
function phaseDuration(state: ZampaState): number {
  switch (state.phase) {
    case 'shrink':
      return ZAMPA.shrinkSeconds;
    case 'swallow':
      return ZAMPA.swallowSeconds;
    case 'restore':
      return ZAMPA.restoreSeconds;
    case 'notice':
      return ZAMPA.reducedNoticeSeconds;
    default:
      return 0;
  }
}

function clamp01(v: number): number {
  return Math.min(1, Math.max(0, v));
}

function easeOutCubic(t: number): number {
  const u = 1 - t;
  return 1 - u * u * u;
}

function easeInOut(t: number): number {
  return t * t * (3 - 2 * t);
}

/**
 * Advance the zampa machine by `dt` seconds. Pure: the input state is never
 * mutated. Non-positive `dt` leaves the state untouched.
 */
export function stepZampa(state: ZampaState, dt: number): ZampaState {
  if (dt <= 0) return state;
  switch (state.phase) {
    case 'idle':
    case 'done':
      return state;
    case 'shrink': {
      const phaseTime = state.phaseTime + dt;
      if (phaseTime < phaseDuration(state)) return { ...state, phaseTime };
      return { ...state, phase: 'swallow', phaseTime: phaseTime - phaseDuration(state) };
    }
    case 'swallow': {
      const phaseTime = state.phaseTime + dt;
      if (phaseTime < phaseDuration(state)) return { ...state, phaseTime };
      return { ...state, phase: 'restore', phaseTime: phaseTime - phaseDuration(state) };
    }
    case 'restore': {
      const phaseTime = state.phaseTime + dt;
      if (phaseTime < phaseDuration(state)) return { ...state, phaseTime };
      return { ...state, phase: 'done', phaseTime: 0 };
    }
    case 'notice': {
      const phaseTime = state.phaseTime + dt;
      if (phaseTime < phaseDuration(state)) return { ...state, phaseTime };
      return { ...state, phase: 'done', phaseTime: 0 };
    }
  }
}

/** Scale for a quantized step index `k` of `count` (0 = full, count = small). */
function shrinkScale(k: number): number {
  return 1 - (1 - ZAMPA.minScale) * clamp01(k / ZAMPA.steps);
}

/** Scale for a quantized restore step index `k` of ZAMPA.restoreSteps. */
function restoreScale(k: number): number {
  return ZAMPA.minScale + (1 - ZAMPA.minScale) * clamp01(k / ZAMPA.restoreSteps);
}

/** Derive the render pose for the current zampa state. Pure. */
export function zampaPose(state: ZampaState): ZampaPose {
  const rest: ZampaPose = {
    active: false,
    finished: false,
    progress: 0,
    step: 0,
    steps: ZAMPA.steps,
    scale: 1,
    mouthOpen: 1,
    swallow: 0,
    indicator: false,
  };
  switch (state.phase) {
    case 'idle':
      return rest;
    case 'done':
      return { ...rest, finished: true };
    case 'shrink': {
      const duration = phaseDuration(state);
      const progress = clamp01(state.phaseTime / duration);
      // Small visible steps: `steps + 1` held levels (0..steps), each held
      // for the same slice of the shrink, so the last level (the small final
      // size) is held before the swallow takes over.
      const step = Math.min(
        ZAMPA.steps,
        Math.floor((state.phaseTime / duration) * (ZAMPA.steps + 1)),
      );
      return {
        active: true,
        finished: false,
        progress,
        step,
        steps: ZAMPA.steps,
        scale: shrinkScale(step),
        mouthOpen: 1 + (ZAMPA.mouthOpenWide - 1) * easeOutCubic(progress),
        swallow: 0,
        indicator: false,
      };
    }
    case 'swallow': {
      const duration = phaseDuration(state);
      const progress = clamp01(state.phaseTime / duration);
      // The front end is drawn in during the first 60% of the swallow; the
      // mouth closes from exaggerated wide over the first 85%.
      const swallow = easeInOut(clamp01(progress / 0.6));
      const close = easeInOut(clamp01(progress / 0.85));
      return {
        active: true,
        finished: false,
        progress,
        step: ZAMPA.steps,
        steps: ZAMPA.steps,
        scale: ZAMPA.minScale,
        mouthOpen: ZAMPA.mouthOpenWide - (ZAMPA.mouthOpenWide - 1) * close,
        swallow,
        indicator: false,
      };
    }
    case 'restore': {
      const duration = phaseDuration(state);
      const progress = clamp01(state.phaseTime / duration);
      const step = Math.min(
        ZAMPA.restoreSteps,
        Math.floor((state.phaseTime / duration) * (ZAMPA.restoreSteps + 1)),
      );
      // The swallowed content returns over the last third of the restore.
      const swallow =
        progress <= 0.65 ? 1 : 1 - easeInOut(clamp01((progress - 0.65) / 0.35));
      return {
        active: true,
        finished: false,
        progress,
        step,
        steps: ZAMPA.steps,
        scale: restoreScale(step),
        mouthOpen: 1,
        swallow,
        indicator: false,
      };
    }
    case 'notice': {
      const duration = phaseDuration(state);
      const progress = clamp01(state.phaseTime / duration);
      return {
        active: true,
        finished: false,
        progress,
        step: 0,
        steps: ZAMPA.steps,
        scale: 1,
        mouthOpen: 1,
        swallow: 0,
        indicator: true,
      };
    }
  }
}

/** The mouth's offset below the orb centre, as a fraction of the orb radius. */
export const MOUTH_ORB_OFFSET = 0.22;

/** A rectangle in viewport pixels. */
export interface Box {
  left: number;
  top: number;
  width: number;
  height: number;
}

/** The centre of the mascot's form clear box (the ball's bounding box). */
export function zampaBallCentre(clearBox: Box): { x: number; y: number } {
  return { x: clearBox.left + clearBox.width / 2, y: clearBox.top + clearBox.height / 2 };
}

/**
 * How far the stage content drifts during the shrink so the ball stays
 * centred in — and never clipped by — the shrinking window. The window
 * shrinks about its own centre (the base window centre stays fixed on the
 * desktop), so the window's centre in window-local pixels is
 * (viewport * scale) / 2; the ball centre starts at its solved docked spot
 * (shift 0 at rest) and drifts monotonically toward that window centre,
 * reaching full centring at the small final size. Pure; the framing
 * containment test proves the clear box stays inside the window bounds at
 * every step of the shrink, swallow and restore.
 */
export function zampaBallShift(
  clearBox: Box,
  viewport: { width: number; height: number },
  scale: number,
): { dx: number; dy: number } {
  if (scale >= 1) return { dx: 0, dy: 0 };
  const centre = zampaBallCentre(clearBox);
  const range = 1 - ZAMPA.minScale;
  const t = range > 0 ? clamp01((1 - scale) / range) : 1;
  return {
    dx: ((viewport.width * scale) / 2 - centre.x) * t,
    dy: ((viewport.height * scale) / 2 - centre.y) * t,
  };
}

/**
 * The mascot's mouth point in viewport pixels: directly below the orb centre
 * by `MOUTH_ORB_OFFSET` of the orb's apparent radius — the point the pet
 * window and the browser stage shrink toward. Pure.
 */
export function zampaMouthPoint(orb: { center: { x: number; y: number }; radius: number }): {
  x: number;
  y: number;
} {
  return { x: orb.center.x, y: orb.center.y + orb.radius * MOUTH_ORB_OFFSET };
}

/** The mouth anchor as normalized [0,1] fractions of the viewport. Pure. */
export function zampaAnchor(
  orb: { center: { x: number; y: number }; radius: number },
  viewport: { width: number; height: number },
): { x: number; y: number } {
  const mouth = zampaMouthPoint(orb);
  const width = viewport.width > 0 ? viewport.width : 1;
  const height = viewport.height > 0 ? viewport.height : 1;
  return {
    x: clamp01(mouth.x / width),
    y: clamp01(mouth.y / height),
  };
}
