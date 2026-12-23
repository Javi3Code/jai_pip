/**
 * Pure speech-rhythm helper (PIP-09 T1, S2): the mouth open factor (0..1)
 * as a deterministic function of elapsed time and audio duration. No DOM,
 * no audio device — the scene samples this every frame while speaking.
 *
 * The rhythm is a speech cadence, not a baked constant: syllable-like
 * |sin| openings at `SPEECH_SYLLABLES_PER_SECOND`, a slow amplitude drift
 * so consecutive syllables are not identical, and fades that tie the
 * envelope to the utterance — it opens from closed and closes back to
 * closed exactly with the audio.
 */

/** Speech cadence: syllable openings per second (deterministic). */
export const SPEECH_SYLLABLES_PER_SECOND = 4.2;

/** Fade-in window at the start of the utterance (ms). */
const FADE_IN_MS = 80;

/** Fade-out window at the end of the utterance, as a ratio of its duration. */
const FADE_OUT_RATIO = 0.15;

function clamp01(v: number): number {
  return Math.min(1, Math.max(0, v));
}

/**
 * Mouth open factor for the current moment of an utterance.
 *
 * @param elapsedMs  milliseconds since the utterance started.
 * @param durationMs total audio duration in ms; anything non-positive or
 *                   non-finite yields 0 (no rhythm without audio).
 */
export function speechOpenFactor(elapsedMs: number, durationMs: number): number {
  if (!Number.isFinite(durationMs) || durationMs <= 0) return 0;

  const tMs = Math.min(Math.max(elapsedMs, 0), durationMs);
  const t = tMs / 1000;

  // Syllable envelope: sharp |sin| openings at the speech cadence.
  const syllable = Math.abs(Math.sin(Math.PI * SPEECH_SYLLABLES_PER_SECOND * t));
  const shaped = Math.pow(syllable, 0.7);

  // Slow amplitude drift so consecutive syllables are not identical.
  const drift = 0.78 + 0.22 * Math.sin(2 * Math.PI * 0.85 * t + 1.1);

  // The envelope follows the audio: closed at the start, closed at the end.
  const fadeIn = Math.min(1, tMs / FADE_IN_MS);
  const fadeOut = Math.min(1, (durationMs - tMs) / (durationMs * FADE_OUT_RATIO));

  return clamp01(shaped * drift * fadeIn * fadeOut);
}