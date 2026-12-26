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

/**
 * The localStorage key the META save lives under (Slice D). Deliberately a
 * SEPARATE key from SAVE_KEY: the meta layer (achievements, daily loop,
 * skins) gets its own loadMeta/saveMeta reusing the ProgressStorage
 * interface, so the progression save is never bumped or migrated for meta
 * state (save.ts's policy is "reject, never migrate blindly").
 */
export const META_KEY = 'pip-meta';

/** The meta save schema version — a mismatch is rejected, never migrated blindly. */
export const META_VERSION = 1;

/** Achievement tunables (D1, S1). The predicate table in ./achievements.ts
 * reads these — the thresholds are tunable in one place, never baked in. */
export const ACHIEVEMENTS = {
  /** Completed runs for the busy-hands badge. */
  caringPets: 10,
  /** Total XP for the century badge. */
  centuryXp: 100,
  /** Level for the rising badge. */
  risingLevel: 5,
  /** Bond points for the best-friend badge (the top tier). */
  bestFriendBond: 700,
  /** Streak days for the on-a-roll badge. */
  streakDays: 3,
  /** Completed daily quests for the taskmaster badge. */
  taskmasterQuests: 5,
} as const;

/** Daily-loop tunables (D2, S1). The pure module in ./daily.ts reads these
 * — the quest targets are tunable in one place, never baked in. */
export const DAILY = {
  /** Completed runs that complete the daily run quest. */
  questRunTarget: 3,
  /** Care events that complete the daily care quest. */
  questPetTarget: 2,
} as const;