/**
 * Pure evolution form-selection (C3, S8: the mascot's form changes at level
 * thresholds).
 *
 * Pure module: NO three.js imports, no DOM, no side effects — the same
 * pattern as ./physics.ts and ./eat.ts. `evolutionStageForLevel` is a pure
 * function of the level; the R3F component in ./Mascot.tsx reads the stage
 * and eases the body scale / accent glow toward it in `useFrame`. Every
 * number the form uses lives in `EVOLUTION` in ./contract.ts — the stage
 * table below is built index-aligned from those arrays, so balance is
 * tunable in one place.
 *
 * Stages (index-aligned with EVOLUTION.thresholds):
 *
 *   spark  (level 1+)   the base contract form
 *   glow   (level 5+)   a little larger, accents a little brighter
 *   pulse  (level 10+)  a floating halo ring
 *   surge  (level 20+)  halo + orbiting sparks
 *   zenith (level 35+)  crown + orbiting sparks, the fullest form
 *
 * Honesty: the stage is a deterministic function of the real level — the
 * form never changes without the level changing, and levels below 1 clamp
 * to the base stage instead of fabricating one.
 */

import { EVOLUTION } from './contract.ts';

export { EVOLUTION };

/** The accessory a stage renders on top of the rest pose. */
export type EvolutionAccessory = 'none' | 'halo' | 'crown';

/** One evolution stage: the form at a level band. */
export interface EvolutionStage {
  /** Stable stage id (EVOLUTION.names). */
  id: string;
  /** Display name (EVOLUTION.names). */
  name: string;
  /** The lowest level this stage covers. */
  minLevel: number;
  /** Body scale multiplier (1 = the contract body). */
  scale: number;
  /** Accent glow multiplier (1 = the contract glow). */
  glow: number;
  /** The accessory rendered for this stage. */
  accessory: EvolutionAccessory;
  /** Whether orbiting sparks are rendered for this stage. */
  orbiters: boolean;
}

const ACCESSORIES: readonly EvolutionAccessory[] = EVOLUTION.accessories as readonly EvolutionAccessory[];

/** The full stage table, index-aligned with the EVOLUTION tunables. */
export const EVOLUTION_STAGES: readonly EvolutionStage[] = EVOLUTION.names.map((name, i) => ({
  id: name,
  name,
  minLevel: i === 0 ? 1 : EVOLUTION.thresholds[i - 1],
  scale: EVOLUTION.scales[i],
  glow: EVOLUTION.glow[i],
  accessory: ACCESSORIES[i],
  orbiters: EVOLUTION.orbiters[i],
}));

/**
 * The stage for a level: the last threshold reached (inclusive). Levels
 * below 1 clamp to the base stage; levels past the last threshold stay at
 * the top stage. Pure.
 */
export function evolutionStageForLevel(level: number): EvolutionStage {
  let stage = EVOLUTION_STAGES[0];
  for (const candidate of EVOLUTION_STAGES) {
    if (level >= candidate.minLevel) stage = candidate;
  }
  return stage;
}

/**
 * The next stage above the level, or null at the top stage. Pure.
 */
export function nextEvolutionStage(level: number): EvolutionStage | null {
  const current = evolutionStageForLevel(level);
  const index = EVOLUTION_STAGES.indexOf(current);
  return index >= 0 && index + 1 < EVOLUTION_STAGES.length
    ? EVOLUTION_STAGES[index + 1]
    : null;
}

/**
 * Progress 0..1 toward the next stage by level distance (0 at a stage
 * start, 1 at the top stage). Pure.
 */
export function evolutionRatioToNext(level: number): number {
  const current = evolutionStageForLevel(level);
  const next = nextEvolutionStage(level);
  if (next === null) return 1;
  const span = next.minLevel - current.minLevel;
  if (span <= 0) return 1;
  return Math.min(1, Math.max(0, (level - current.minLevel) / span));
}