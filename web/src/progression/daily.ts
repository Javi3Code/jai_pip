/**
 * Pure daily loop: day-keyed quest progress + streaks (D2, S1: PIP lives
 * between sessions — the daily loop is what "living" means day to day).
 *
 * Pure module: NO clock, NO DOM, no side effects — the day key is INJECTED
 * (the same pattern as `savedAt` in ./save.ts), so every function is a pure
 * function of (state, dayKey) and unit-testable with explicit days. The
 * React wrapper (./useMeta.ts) supplies today's key from the real clock.
 *
 * Model:
 * - Quests are per-day: the run quest (DAILY.questRunTarget completed runs)
 *   and the care quest (DAILY.questPetTarget care events). Progress resets
 *   when the day key rolls over; a quest completes exactly once, when its
 *   target is first reached that day.
 * - A streak counts consecutive ACTIVE days (a day with at least one
 *   recorded run or pet). A gap resets it to one; the best streak is kept
 *   as history. `checkDay` (the boot check) resets a stale streak to zero
 *   honestly — a streak is only ever claimed for days that were active.
 *
 * Honesty invariant: `recordActivity` throws a RangeError on a malformed day
 * key and changes nothing; the input state is never mutated.
 */

import { DAILY } from './constants.ts';

/** The per-day quest progress: which day it belongs to and the counts. */
export interface DailyQuestState {
  /** The day the progress belongs to (null = none recorded yet). */
  day: string | null;
  /** Completed runs on that day. */
  runs: number;
  /** Care events on that day. */
  pets: number;
}

/** The daily state: last active day, streaks and the per-day quests. */
export interface DailyState {
  /** The last day with recorded activity (YYYY-MM-DD, or null). */
  lastActiveDay: string | null;
  /** The current streak of consecutive active days (0 when stale/none). */
  streak: number;
  /** The best streak ever (history — never lost to a break). */
  bestStreak: number;
  /** The per-day quest progress. */
  quests: DailyQuestState;
}

/** The kinds of activity the daily loop records (the two award sites). */
export type DailyActivityKind = 'run' | 'pet';

/** The honest picture of today's quest progress. */
export interface QuestProgressView {
  /** The day the progress belongs to (null = none today). */
  day: string | null;
  /** Completed runs today. */
  runs: number;
  /** The run quest target. */
  runTarget: number;
  /** Care events today. */
  pets: number;
  /** The care quest target. */
  petTarget: number;
  /** The run quest is complete today. */
  runQuestComplete: boolean;
  /** The care quest is complete today. */
  careQuestComplete: boolean;
  /** Both quests are complete today. */
  allComplete: boolean;
}

/** The honest report of one recorded activity. */
export interface DailyAward {
  /** The new state (a fresh object; the input is never mutated). */
  state: DailyState;
  /** True when the award landed on a new day (the quests rolled over). */
  dayRolled: boolean;
  /** The streak after the award. */
  streak: number;
  /** Quests completed by THIS award (0, 1 or 2 — never re-completed). */
  questsCompletedNow: number;
  /** Today's quest progress after the award. */
  quests: QuestProgressView;
}

/** The fresh daily state: no activity, zero streaks. */
export function createDailyState(): DailyState {
  return {
    lastActiveDay: null,
    streak: 0,
    bestStreak: 0,
    quests: { day: null, runs: 0, pets: 0 },
  };
}

/** Format a Date as a local YYYY-MM-DD day key. Pure. */
export function dayKeyFromDate(date: Date): string {
  const year = date.getFullYear();
  const month = String(date.getMonth() + 1).padStart(2, '0');
  const day = String(date.getDate()).padStart(2, '0');
  return `${year}-${month}-${day}`;
}

/** Parse a YYYY-MM-DD key into a UTC midnight timestamp, or null when the
 * key is malformed or an impossible date (2026-02-30). Pure. */
function parseDayKey(key: string): number | null {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(key);
  if (match === null) return null;
  const year = Number(match[1]);
  const month = Number(match[2]);
  const day = Number(match[3]);
  if (month < 1 || month > 12 || day < 1 || day > 31) return null;
  const time = Date.UTC(year, month - 1, day);
  const check = new Date(time);
  if (
    check.getUTCFullYear() !== year ||
    check.getUTCMonth() !== month - 1 ||
    check.getUTCDate() !== day
  ) {
    return null;
  }
  return time;
}

/** Format a UTC midnight timestamp as a YYYY-MM-DD day key. Pure. */
function formatDayKey(time: number): string {
  return new Date(time).toISOString().slice(0, 10);
}

/** True when the value is a well-formed YYYY-MM-DD day key. Pure. */
export function isDayKey(value: unknown): value is string {
  return typeof value === 'string' && parseDayKey(value) !== null;
}

/** The day key before `key`, or null when `key` is malformed. Pure. */
export function previousDayKey(key: string): string | null {
  const time = parseDayKey(key);
  if (time === null) return null;
  return formatDayKey(time - 86_400_000);
}

/**
 * Derive today's quest progress. Progress recorded on another day reads as
 * zeros — the quests are per-day, never carried over. Pure.
 */
export function questProgress(state: DailyState, dayKey: string): QuestProgressView {
  const sameDay = state.quests.day === dayKey;
  const runs = sameDay ? state.quests.runs : 0;
  const pets = sameDay ? state.quests.pets : 0;
  const runQuestComplete = runs >= DAILY.questRunTarget;
  const careQuestComplete = pets >= DAILY.questPetTarget;
  return {
    day: sameDay ? dayKey : null,
    runs,
    runTarget: DAILY.questRunTarget,
    pets,
    petTarget: DAILY.questPetTarget,
    runQuestComplete,
    careQuestComplete,
    allComplete: runQuestComplete && careQuestComplete,
  };
}

/**
 * Record one activity on `dayKey`. Pure: returns a fresh state plus the
 * honest report. A malformed day key throws a RangeError and changes
 * nothing. The streak grows on consecutive active days and resets to one
 * after a gap; the quests roll over on a new day and complete exactly once.
 */
export function recordActivity(
  state: DailyState,
  dayKey: string,
  kind: DailyActivityKind,
): DailyAward {
  if (!isDayKey(dayKey)) {
    throw new RangeError(`recordActivity: day key must be YYYY-MM-DD, got ${String(dayKey)}`);
  }
  // A new day rolls the quest progress over — never carried across days.
  const dayRolled = state.quests.day !== dayKey;
  const quests = dayRolled
    ? { day: dayKey, runs: 0, pets: 0 }
    : { ...state.quests };
  if (kind === 'run') quests.runs += 1;
  else quests.pets += 1;

  // Streak: unchanged on the same active day, +1 on the consecutive day
  // after the last active one, 1 after a gap (or on the first ever day).
  let streak = state.streak;
  if (state.lastActiveDay !== dayKey) {
    const previous = state.lastActiveDay === null ? null : previousDayKey(dayKey);
    streak = state.lastActiveDay !== null && previous === state.lastActiveDay
      ? state.streak + 1
      : 1;
  }

  // Quests complete exactly when their target is first reached that day.
  let questsCompletedNow = 0;
  if (kind === 'run' && quests.runs === DAILY.questRunTarget) questsCompletedNow += 1;
  if (kind === 'pet' && quests.pets === DAILY.questPetTarget) questsCompletedNow += 1;

  const next: DailyState = {
    lastActiveDay: dayKey,
    streak,
    bestStreak: Math.max(state.bestStreak, streak),
    quests,
  };
  return { state: next, dayRolled, streak, questsCompletedNow, quests: questProgress(next, dayKey) };
}

/**
 * The boot daily check: a streak whose last active day is neither today nor
 * yesterday is stale — it resets to zero honestly (the best streak is
 * history and stays). Pure: the input state is never mutated; an unchanged
 * state is returned as-is.
 */
export function checkDay(state: DailyState, dayKey: string): DailyState {
  if (state.lastActiveDay === null) return state;
  if (state.lastActiveDay === dayKey) return state;
  if (previousDayKey(dayKey) === state.lastActiveDay) return state;
  return { ...state, streak: 0 };
}