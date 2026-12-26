/**
 * Contract-style tunables for the PIP progression core (Slice C).
 *
 * Every number the progression, mood, bonding and save layers use lives
 * here — the logic modules stay deterministic and the balance can be
 * re-tuned without touching behaviour. Pure data + pure derivation
 * helpers only: no DOM, no storage, no side effects (the same pattern as
 * ../mascot/contract.ts).
 */

/** XP/level curve tunables (C1, S8). */
export const XP = {
  /** XP needed to go from level 1 to level 2. */
  baseStep: 100,
  /** Extra XP each further level costs over the previous one. */
  growthPerLevel: 20,
  /** The level the progression caps at (XP keeps accruing past it). */
  maxLevel: 50,
} as const;

/** Mood decay windows in seconds (C2, S1). */
export const MOOD = {
  /** excited -> happy after this much time. */
  excitedToHappySeconds: 20,
  /** love -> happy after this much time. */
  loveToHappySeconds: 15,
  /** happy -> neutral after this much time. */
  happyToNeutralSeconds: 60,
  /** neutral -> sad after this much idle time (the neglect decay). */
  neutralToSadSeconds: 300,
  /** tired -> neutral after this much rest. */
  tiredToNeutralSeconds: 45,
} as const;

/** Bonding/affinity tunables (C6, S1). */
export const BOND = {
  /** Bond points gained per care interaction. */
  careGain: 10,
  /** Bond points gained per completed work session. */
  workGain: 5,
  /** Bond points gained per level-up. */
  levelUpGain: 50,
  /** The bond cap — growth clamps here, never past. */
  max: 1000,
  /** Bond points at which each tier starts (index = tier). */
  tiers: [0, 100, 250, 450, 700] as readonly number[],
  /** Display names for the tiers, index-aligned with `tiers`. */
  tierNames: ['stranger', 'acquainted', 'friend', 'companion', 'best friend'] as readonly string[],
} as const;

/** The localStorage key the save lives under (S10: local, gitignored). */
export const SAVE_KEY = 'pip-progression';

/** The save schema version — a mismatch is rejected, never migrated blindly. */
export const SAVE_VERSION = 1;