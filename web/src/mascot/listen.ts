/**
 * Pure listening-level shaping for the STT listening pose.
 *
 * Pure module: NO three.js imports, NO DOM, no audio device. Two honest
 * sources feed it:
 * - the REAL capture level: the mic adapter (../stt/mic.ts) measures the
 *   input buffer RMS through `bufferRms` + `normalizeLevel` and smooths it
 *   with `stepLevel`; the scene samples the session's level getter every
 *   frame — the listening pose follows real speech, never a fake meter;
 * - the PREVIEW-ONLY deterministic pulse (`previewListeningLevel`, used only
 *   by `?pip-state=listening`, flagged by `data-pip-preview="1"`): no capture
 *   runs, the pose presents a marked periodic level so a capture shows the
 *   state alive. It never claims real audio.
 *
 * `listeningReaction` maps a level 0..1 to subtle additive mic-bar glow, eye
 * widen and mouth openness. Under `prefers-reduced-motion` the scene skips
 * the level reaction: the listening pose holds its steady base.
 */

/** Tunables of the listening-level reaction and the preview pulse. */
export const LISTEN = {
  /** RMS that reads as full level (normal speech sits well below 1). */
  fullScaleRms: 0.2,
  /** Rise per second — the pose follows speech quickly without snapping. */
  attackRate: 16,
  /** Fall per second — a pause fades gently. */
  releaseRate: 5,
  /** Additive mic-bar boost at full level (state base micBoost + this). */
  micBoost: 1.1,
  /** Additive accent glow at full level. */
  glow: 0.14,
  /** Additive eye widen at full level (state base eyeWiden + this). */
  eyeWiden: 0.08,
  /** Additive mouth openness at full level (state base mouthOpen + this). */
  mouthOpen: 0.3,
  /** Preview-only pulse: period (ms), floor and peak (0..1). */
  previewPeriodMs: 1500,
  previewFloor: 0.2,
  previewPeak: 0.9,
} as const;

/** The listening pose reaction for one level. */
export interface ListeningReaction {
  /** Additive mic-bar glow multiplier. */
  micBoost: number;
  /** Additive accent glow multiplier. */
  glow: number;
  /** Additive eye widen multiplier. */
  eyeWiden: number;
  /** Additive mouth openness multiplier. */
  mouthOpen: number;
}

export const ZERO_LISTENING_REACTION: ListeningReaction = {
  micBoost: 0,
  glow: 0,
  eyeWiden: 0,
  mouthOpen: 0,
};

function clamp01(v: number): number {
  return Math.min(1, Math.max(0, Number.isFinite(v) ? v : 0));
}

/** RMS of a sample buffer (0 for empty/non-finite samples). Pure. */
export function bufferRms(samples: ArrayLike<number>): number {
  const n = samples.length;
  if (n === 0) return 0;
  let sum = 0;
  for (let i = 0; i < n; i++) {
    const s = samples[i];
    if (Number.isFinite(s)) sum += s * s;
  }
  return Math.sqrt(sum / n);
}

/** Normalize an RMS reading to the 0..1 level scale. Pure. */
export function normalizeLevel(rms: number): number {
  if (!Number.isFinite(rms) || rms <= 0) return 0;
  return clamp01(rms / LISTEN.fullScaleRms);
}

/** Attack/release smoothing of the level with an explicit dt (seconds). Pure. */
export function stepLevel(current: number, target: number, dt: number): number {
  if (!Number.isFinite(dt) || dt <= 0) return current;
  const from = clamp01(current);
  const to = clamp01(target);
  const rate = to > from ? LISTEN.attackRate : LISTEN.releaseRate;
  const k = Math.min(1, rate * dt);
  return clamp01(from + (to - from) * k);
}

/** The preview-only deterministic level pulse (cyclic raised cosine). Pure. */
export function previewListeningLevel(nowMs: number): number {
  if (!Number.isFinite(nowMs)) return 0;
  const period = LISTEN.previewPeriodMs;
  const phase = ((nowMs % period) + period) % period / period;
  const wave = 0.5 - 0.5 * Math.cos(2 * Math.PI * phase);
  return LISTEN.previewFloor + (LISTEN.previewPeak - LISTEN.previewFloor) * wave;
}

/** Map a 0..1 level to the additive listening pose reaction. Pure. */
export function listeningReaction(level: number): ListeningReaction {
  const l = clamp01(level);
  return {
    micBoost: LISTEN.micBoost * l,
    glow: LISTEN.glow * l,
    eyeWiden: LISTEN.eyeWiden * l,
    mouthOpen: LISTEN.mouthOpen * l,
  };
}
