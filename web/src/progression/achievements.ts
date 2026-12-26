/**
 * Pure achievements/badges layer (D1, S1: PIP is a living companion with a
 * collection to grow).
 *
 * Pure module: no DOM, no storage, no side effects — the same pattern as
 * ./bond.ts. Achievements are a predicate table evaluated against the
 * `ProgressionCoreState` + the lifetime counters; they are DERIVED from the
 * core's honest `CoreOutcome` (`leveledUp`, `xpGained`, `moodChanged`) and
 * never part of the state machine — `core.ts` is NOT extended. The
 * unlocked-set is new persisted state (./meta.ts); this module only decides
 * which achievements are newly true.
 *
 * Honesty invariant: an achievement unlocks only when its predicate is
 * actually true of the real state + counters — never fabricated, never
 * re-reported once unlocked.
 */

import { ACHIEVEMENTS, BOND } from './constants.ts';
import type { CoreOutcome, ProgressionCoreState } from './core.ts';

/** The lifetime counters the achievement predicates read (persisted in the
 * meta save; fed from the honest `CoreOutcome` at the two award sites). */
export interface AchievementCounters {
  /** Completed work sessions (runSend's completedWork site). */
  runs: number;
  /** Care/pet events (handlePet's care site). */
  pets: number;
  /** Levels gained (from the outcome's level delta). */
  levelUps: number;
  /** Daily quests completed (cumulative, from the daily loop). */
  questsCompleted: number;
  /** The best daily streak ever (kept from the daily loop). */
  bestStreak: number;
}

/** The fresh counters: all zero. */
export function createAchievementCounters(): AchievementCounters {
  return { runs: 0, pets: 0, levelUps: 0, questsCompleted: 0, bestStreak: 0 };
}

/** The context an achievement predicate is evaluated against. */
export interface AchievementContext {
  /** The real core state AFTER the event. */
  state: ProgressionCoreState;
  /** The lifetime counters AFTER the event. */
  counters: AchievementCounters;
}

/** One achievement: identity + the predicate that decides it. */
export interface Achievement {
  /** Stable id (persisted in the meta save's unlocked set). */
  id: string;
  /** Display name. */
  name: string;
  /** What it takes — shown in the popover. */
  description: string;
  /** True when the achievement is earned. Pure. */
  test(context: AchievementContext): boolean;
}

/** The top bond tier's threshold (the best-friend badge). */
const TOP_BOND_TIER = BOND.tiers[BOND.tiers.length - 1];

/**
 * The predicate table. Every entry reads ONLY the real state + counters —
 * the thresholds live in ./constants.ts (`ACHIEVEMENTS`), never baked in.
 */
export const ACHIEVEMENT_TABLE: readonly Achievement[] = [
  {
    id: 'first-steps',
    name: 'First Steps',
    description: 'Complete your first work session',
    test: ({ counters }) => counters.runs >= 1,
  },
  {
    id: 'first-level-up',
    name: 'Level Up!',
    description: 'Reach your first level-up',
    test: ({ counters }) => counters.levelUps >= 1,
  },
  {
    id: 'century',
    name: 'Century',
    description: `Earn ${ACHIEVEMENTS.centuryXp} XP in total`,
    test: ({ state }) => state.progression.xp >= ACHIEVEMENTS.centuryXp,
  },
  {
    id: 'rising',
    name: 'Rising',
    description: `Reach level ${ACHIEVEMENTS.risingLevel}`,
    test: ({ state }) => state.progression.level >= ACHIEVEMENTS.risingLevel,
  },
  {
    id: 'busy-hands',
    name: 'Busy Hands',
    description: `Pet PIP ${ACHIEVEMENTS.caringPets} times`,
    test: ({ counters }) => counters.pets >= ACHIEVEMENTS.caringPets,
  },
  {
    id: 'smitten',
    name: 'Smitten',
    description: 'Make PIP feel love',
    test: ({ state }) => state.mood.mood === 'love',
  },
  {
    id: 'best-friend',
    name: 'Best Friend',
    description: `Reach the top bond tier (${TOP_BOND_TIER} bond)`,
    test: ({ state }) => state.bond.points >= TOP_BOND_TIER,
  },
  {
    id: 'on-a-roll',
    name: 'On a Roll',
    description: `Keep a ${ACHIEVEMENTS.streakDays}-day streak`,
    test: ({ counters }) => counters.bestStreak >= ACHIEVEMENTS.streakDays,
  },
  {
    id: 'taskmaster',
    name: 'Taskmaster',
    description: `Complete ${ACHIEVEMENTS.taskmasterQuests} daily quests`,
    test: ({ counters }) => counters.questsCompleted >= ACHIEVEMENTS.taskmasterQuests,
  },
];

/** Find an achievement by id, or null when unknown. Pure. */
export function achievementById(id: string): Achievement | null {
  return ACHIEVEMENT_TABLE.find((achievement) => achievement.id === id) ?? null;
}

/**
 * Update the counters from one honest core outcome at an award site. Pure:
 * a work run counts the run and the levels the outcome actually gained; a
 * care event counts the pet. The input counters are never mutated.
 */
export function countersFromOutcome(
  counters: AchievementCounters,
  outcome: CoreOutcome,
  kind: 'work' | 'care',
): AchievementCounters {
  if (kind === 'work') {
    const levelsGained = Math.max(0, outcome.newLevel - outcome.previousLevel);
    return { ...counters, runs: counters.runs + 1, levelUps: counters.levelUps + levelsGained };
  }
  return { ...counters, pets: counters.pets + 1 };
}

/**
 * Which not-yet-unlocked achievements are NOW true of the real state +
 * counters. Pure: table order, already-unlocked ids are never re-reported.
 */
export function newlyUnlockedAchievements(
  state: ProgressionCoreState,
  counters: AchievementCounters,
  unlocked: readonly string[],
): readonly Achievement[] {
  const context: AchievementContext = { state, counters };
  return ACHIEVEMENT_TABLE.filter(
    (achievement) => !unlocked.includes(achievement.id) && achievement.test(context),
  );
}