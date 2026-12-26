/**
 * Pure XP/levels progression model (C1 logic, S8: «progresión web up»).
 *
 * Pure module: no DOM, no storage, no side effects — the same pattern as
 * ../mascot/eat.ts. XP accrues from completed work via `awardXp`; levels
 * follow the deterministic curve in ./constants.ts (`XP`). The presentation
 * layer (the on-screen XP/level indicator, a follow-up) consumes the public
 * API here and never re-derives the curve itself.
 *
 * Honesty invariant: `awardXp` only ever reports XP that was actually
 * awarded — invalid amounts throw instead of being silently swallowed, and
 * the input state is never mutated.
 */

import { XP } from './constants.ts';

/** The XP/level state. */
export interface ProgressionState {
  /** Total XP accrued (keeps counting past the max level). */
  xp: number;
  /** The current level, 1..XP.maxLevel. */
  level: number;
}

/** The result of awarding XP: the new state plus what actually happened. */
export interface XpAward {
  /** The new state (a fresh object; the input is never mutated). */
  state: ProgressionState;
  /** The XP amount that was awarded. */
  xpGained: number;
  /** True when the award crossed at least one level threshold. */
  leveledUp: boolean;
  /** The level before the award. */
  previousLevel: number;
  /** The level after the award. */
  newLevel: number;
  /** How many levels were gained (0 when none). */
  levelsGained: number;
}

/** The progress inside the current level, for indicator-style consumers. */
export interface LevelProgress {
  /** The current level. */
  level: number;
  /** XP accrued inside the current level (0 at level 1's start). */
  xpIntoLevel: number;
  /** XP needed to reach the next level. */
  xpNeeded: number;
  /** Progress 0..1 towards the next level (1 at the max level). */
  ratio: number;
  /** True when the level is capped. */
  atMaxLevel: boolean;
}

/** The fresh progression: level 1, zero XP. */
export function createProgressionState(): ProgressionState {
  return { xp: 0, level: 1 };
}

/** XP needed to go from `level` to `level + 1`. */
export function xpToNextLevel(level: number): number {
  return XP.baseStep + XP.growthPerLevel * (level - 1);
}

/** Total XP required to REACH `level` (0 for level 1). */
export function cumulativeXpForLevel(level: number): number {
  let total = 0;
  for (let l = 1; l < level; l++) total += xpToNextLevel(l);
  return total;
}

/** The level whose XP threshold `xp` has reached, capped at XP.maxLevel. */
export function levelFromXp(xp: number): number {
  let level = 1;
  while (level < XP.maxLevel && xp >= cumulativeXpForLevel(level + 1)) level++;
  return level;
}

/** Derive the progress inside the current level. Pure. */
export function levelProgress(state: ProgressionState): LevelProgress {
  const atMaxLevel = state.level >= XP.maxLevel;
  const xpNeeded = atMaxLevel ? 0 : xpToNextLevel(state.level);
  const xpIntoLevel = atMaxLevel ? 0 : state.xp - cumulativeXpForLevel(state.level);
  return {
    level: state.level,
    xpIntoLevel,
    xpNeeded,
    ratio: atMaxLevel ? 1 : xpNeeded === 0 ? 1 : xpIntoLevel / xpNeeded,
    atMaxLevel,
  };
}

/**
 * Award `amount` XP. Pure: returns a new state plus an honest report of
 * what happened (levels gained, level-up flag). Invalid amounts (negative,
 * NaN, infinite) throw a RangeError — XP is never silently fabricated or
 * silently dropped.
 */
export function awardXp(state: ProgressionState, amount: number): XpAward {
  if (!Number.isFinite(amount) || amount < 0) {
    throw new RangeError(`awardXp: XP amount must be a finite non-negative number, got ${amount}`);
  }
  const previousLevel = state.level;
  const xp = state.xp + amount;
  const newLevel = levelFromXp(xp);
  return {
    state: { xp, level: newLevel },
    xpGained: amount,
    leveledUp: newLevel > previousLevel,
    previousLevel,
    newLevel,
    levelsGained: newLevel - previousLevel,
  };
}