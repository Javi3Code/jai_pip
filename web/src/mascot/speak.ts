/**
 * Pure speech articulation envelope for the mascot mouth (lip-sync feel).
 *
 * Pure module: NO three.js imports, NO DOM, no audio device. `speakAt` maps a
 * speech drive to the mouth articulation at one instant: the syllable rhythm
 * from ../tts/rhythm.ts, breathing fades tied to the audio window, and a
 * steady hold under `prefers-reduced-motion` (the mouth reads speaking, the
 * oscillation stops). The R3F component in ./Mascot.tsx samples it every
 * frame and eases the mouth toward the returned scale.
 *
 * Honesty: a real drive (`preview` absent/false) only articulates inside its
 * own audio window — zero before the start and at the end, zero without a
 * valid duration. The `preview: true` drive is the documented preview-only
 * simulation (`?pip-state=speaking`, flagged by `data-pip-preview="1"`): a
 * deterministic cyclic talk/rest pattern, never a claim of real audio.
 */

import { speechOpenFactor } from '../tts/rhythm.ts';

/** Tunables of the speech articulation envelope. */
export const SPEECH = {
  /** Mouth scale added at full articulation (base smile scale 1 + this). */
  openSpan: 1.7,
  /** Scene ease rate per second following the envelope (crisp lip-sync). */
  ease: 28,
  /** Reduced motion: steady mouth openness while speaking (no oscillation). */
  reducedOpen: 0.34,
  /** Preview-only simulation: synthetic utterance length (ms). */
  previewWindowMs: 3600,
  /** Preview-only simulation: rest gap between simulated utterances (ms). */
  previewRestMs: 700,
} as const;

/** The speech drive the scene samples: a real utterance or the preview. */
export interface SpeechDrive {
  /** Audio duration of the utterance in ms (finite, > 0 for a real drive). */
  durationMs: number;
  /** performance.now() timestamp when the utterance started (real drive). */
  startedAtMs?: number;
  /**
   * Documented preview-only simulation: no audio is playing. The envelope is
   * the deterministic synthetic talk/rest cycle sampled from the wall clock.
   */
  preview?: boolean;
}

/** The articulation at one instant. */
export interface SpeechArticulation {
  /** Mouth openness 0..1 at this instant. */
  open: number;
  /** Mouth scale target: the base smile scale plus the articulation span. */
  mouthScale: number;
  /** Scene ease rate per second to follow the envelope crisply. */
  ease: number;
  /** True when this is the documented preview-only simulation. */
  preview: boolean;
}

function clamp01(v: number): number {
  return Math.min(1, Math.max(0, Number.isFinite(v) ? v : 0));
}

/** Preview-only: true inside the synthetic utterance window (strict interior). */
function previewInWindow(nowMs: number): boolean {
  if (!Number.isFinite(nowMs)) return false;
  const period = SPEECH.previewWindowMs + SPEECH.previewRestMs;
  const t = ((nowMs % period) + period) % period;
  return t > 0 && t < SPEECH.previewWindowMs;
}

/** The preview-only cyclic talk/rest envelope (deterministic, 0..1). */
export function previewSpeechOpen(nowMs: number): number {
  if (!Number.isFinite(nowMs)) return 0;
  const period = SPEECH.previewWindowMs + SPEECH.previewRestMs;
  const t = ((nowMs % period) + period) % period;
  if (t >= SPEECH.previewWindowMs) return 0; // rest gap between utterances
  return speechOpenFactor(t, SPEECH.previewWindowMs);
}

/** The real utterance openness: 0 without a valid window or outside it; steady if reduced. */
export function realSpeechOpen(
  elapsedMs: number,
  durationMs: number,
  reducedMotion: boolean,
): number {
  if (!Number.isFinite(durationMs) || durationMs <= 0) return 0;
  // Window edges are closed BEFORE the reduced-motion branch: outside the
  // speech window (before startedAtMs / at or after the end) the mouth is
  // closed even under reduced motion; inside the window reduced motion holds
  // a steady openness instead of oscillating.
  if (!Number.isFinite(elapsedMs) || elapsedMs <= 0 || elapsedMs >= durationMs) return 0;
  if (reducedMotion) return SPEECH.reducedOpen;
  return speechOpenFactor(elapsedMs, durationMs);
}

/**
 * The articulation for `drive` at `nowMs` (performance.now(), ms).
 * `baseMouthScale` is the state/mood smile scale the articulation opens from.
 * Pure and total: invalid inputs yield the closed mouth (open 0).
 */
export function speakAt(
  drive: SpeechDrive,
  nowMs: number,
  reducedMotion: boolean,
  baseMouthScale = 1,
): SpeechArticulation {
  const base = Number.isFinite(baseMouthScale) ? baseMouthScale : 1;
  const preview = drive.preview === true;
  let open: number;
  if (preview) {
    // Preview-only simulation: closed in the rest gap even under reduced
    // motion; inside the synthetic utterance reduced motion holds steady.
    open = reducedMotion
      ? previewInWindow(nowMs)
        ? SPEECH.reducedOpen
        : 0
      : previewSpeechOpen(nowMs);
  } else {
    open = realSpeechOpen(nowMs - (drive.startedAtMs ?? 0), drive.durationMs, reducedMotion);
  }
  open = clamp01(open);
  return {
    open,
    mouthScale: base + open * SPEECH.openSpan,
    ease: SPEECH.ease,
    preview,
  };
}
