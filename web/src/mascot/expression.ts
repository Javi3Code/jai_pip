/**
 * Pure mood-driven expression mapping (C2 presentation: the mascot's face
 * reflects its mood — S1, the living companion).
 *
 * Pure module: NO three.js imports, no DOM, no side effects — the same
 * pattern as ./physics.ts and ./eat.ts. `expressionForMood` maps a core Mood
 * to a face target; `stepExpression` eases the rendered scalars toward that
 * target with an explicit `dt` (the R3F component in ./Mascot.tsx steps it
 * in `useFrame`). The easing rate lives in `EXPRESSION` in ./contract.ts.
 *
 * The face scalars are render-friendly numbers, never scene objects:
 * - `eyeWidth` / `eyeHeight`: multipliers on the contract eye pills
 *   (1 = the contract shape; < 1 half-closed, > 1 widened).
 * - `curve`: mouth curve, +1 = the resting smile, 0 = flat, -1 = frown
 *   (a single eased scalar so the mouth never snaps between moods).
 * - `mouthOpen`: multiplier on the mouth scale (1 = the resting smile).
 * - `glow`: multiplier on the cyan accent glow (sad dims, excited brightens).
 *
 * Honesty: the mapping is a pure function of the mood — the scene never
 * invents an expression the mood does not carry.
 */

import { EXPRESSION, PALETTE } from './contract.ts';

export { EXPRESSION };

import type { Mood } from '../progression/mood.ts';

/** The face target for one mood: eased render scalars. */
export interface MoodExpression {
  /** Eye width multiplier (1 = the contract pill). */
  eyeWidth: number;
  /** Eye height multiplier (1 = full pill; < 1 half-closed). */
  eyeHeight: number;
  /** Mouth curve: +1 smile, 0 flat, -1 frown. */
  curve: number;
  /** Mouth openness multiplier (1 = the resting smile). */
  mouthOpen: number;
  /** Accent glow multiplier (1 = the contract glow). */
  glow: number;
}

/**
 * The per-mood face targets. Neutral is the contract rest face; the other
 * moods read as: happy (soft smile, slightly open), excited (widest eyes,
 * brightest), love (warm, open), sad (narrowed eyes, frown, dimmed), tired
 * (half-closed eyes, softened mouth, dimmed).
 */
export const MOOD_EXPRESSIONS: Readonly<Record<Mood, MoodExpression>> = {
  neutral: { eyeWidth: 1, eyeHeight: 1, curve: 1, mouthOpen: 1, glow: 1 },
  happy: { eyeWidth: 1.06, eyeHeight: 1.05, curve: 1, mouthOpen: 1.15, glow: 1.1 },
  excited: { eyeWidth: 1.18, eyeHeight: 1.15, curve: 1, mouthOpen: 1.35, glow: 1.35 },
  love: { eyeWidth: 1.12, eyeHeight: 1.1, curve: 1, mouthOpen: 1.2, glow: 1.25 },
  sad: { eyeWidth: 0.92, eyeHeight: 0.72, curve: -1, mouthOpen: 0.9, glow: 0.7 },
  tired: { eyeWidth: 1, eyeHeight: 0.5, curve: 0.4, mouthOpen: 0.95, glow: 0.8 },
};

/** The face target for a mood. Pure. */
export function expressionForMood(mood: Mood): MoodExpression {
  return MOOD_EXPRESSIONS[mood];
}

/**
 * The mouth colour for the current state (`error` shares the warning amber
 * accent; every other state keeps the smile pink or the active skin's mouth
 * colour, so idle / focused / speaking smiles stay intact). Pure.
 */
export function mouthColorFor(warn: boolean, skinMouth: string | null): string {
  if (warn) return PALETTE.warningAmber;
  return skinMouth ?? PALETTE.smilePink;
}

/** The mouth scale where the wide-open cavity takes over from the smile arc. */
export const MOUTH_CAVITY_SCALE = 1.4;

/**
 * Which mouth layer renders at a given mouth scale: the wide cavity (dark
 * opening + cyan rim) and the pink smile arc are mutually exclusive — the
 * smile is hidden as soon as the cavity is meaningfully open, so no stray
 * pink band shows under an open mouth (prompt-open and speech articulation
 * alike). Pure.
 */
export function mouthLayers(scale: number): { cavity: boolean; smile: boolean } {
  const cavity = Number.isFinite(scale) && scale > MOUTH_CAVITY_SCALE;
  return { cavity, smile: !cavity };
}

/** The fresh expression state: the neutral rest face. */
export function createExpressionState(): MoodExpression {
  return { ...MOOD_EXPRESSIONS.neutral };
}

/**
 * Ease every scalar of `current` toward `target` by `dt` seconds (exponential
 * ease at EXPRESSION.easeRate). Pure: non-positive `dt` returns the input
 * state untouched; the input is never mutated.
 */
export function stepExpression(
  current: MoodExpression,
  target: MoodExpression,
  dt: number,
): MoodExpression {
  if (dt <= 0) return current;
  const k = Math.min(1, EXPRESSION.easeRate * dt);
  return {
    eyeWidth: current.eyeWidth + (target.eyeWidth - current.eyeWidth) * k,
    eyeHeight: current.eyeHeight + (target.eyeHeight - current.eyeHeight) * k,
    curve: current.curve + (target.curve - current.curve) * k,
    mouthOpen: current.mouthOpen + (target.mouthOpen - current.mouthOpen) * k,
    glow: current.glow + (target.glow - current.glow) * k,
  };
}