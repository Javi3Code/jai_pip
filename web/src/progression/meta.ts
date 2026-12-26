/**
 * The meta save + meta session (Slice D meta layer): achievements, the
 * daily loop and the skins persist under their OWN storage key (`pip-meta`,
 * META_KEY) with their own loadMeta/saveMeta reusing the ProgressStorage
 * interface — the progression save (./save.ts) is NEVER bumped or migrated
 * for meta state (its policy is "reject, never migrate blindly"; a separate
 * key is the lower-risk seam).
 *
 * The storage is INJECTABLE (the same pattern as ./save.ts), so the whole
 * load/record/persist flow is unit-testable with a fake storage. The React
 * wrapper (./useMeta.ts) is a thin shell: it owns the React state and the
 * day key, this module owns the state transitions and the persist policy.
 *
 * HONESTY INVARIANT (load-bearing): a missing, corrupt, or version-
 * mismatched meta save falls back to a FRESH meta state honestly, reported
 * via the `reason` on the load result. The meta layer never fabricates
 * unlocks, streaks or selections — a save whose selection is not among its
 * unlocked skins, or that names an unknown achievement/skin id, is rejected
 * as corrupt, not trusted.
 */

import {
  resolveUnlockedSkins,
  setSkin,
  skinById,
  type SkinSelectionResult,
} from '../mascot/skins.ts';
import {
  achievementById,
  countersFromOutcome,
  createAchievementCounters,
  newlyUnlockedAchievements,
  type Achievement,
  type AchievementCounters,
} from './achievements.ts';
import {
  checkDay as checkStaleDay,
  createDailyState,
  isDayKey,
  recordActivity,
  type DailyState,
  type QuestProgressView,
} from './daily.ts';
import type { CoreOutcome, ProgressionCoreState } from './core.ts';
import { META_KEY, META_VERSION } from './constants.ts';
import type { ProgressStorage } from './save.ts';

/** The meta state: counters + unlocked sets + the daily loop + the skin. */
export interface MetaState {
  /** The lifetime counters the achievement predicates read. */
  counters: AchievementCounters;
  /** The unlocked achievement ids, in unlock order. */
  unlockedAchievements: string[];
  /** The daily loop state (last active day, streaks, per-day quests). */
  daily: DailyState;
  /** The unlocked skin ids, in table order. */
  unlockedSkins: string[];
  /** The selected skin id (always among `unlockedSkins`). */
  selectedSkin: string | null;
}

/** The outcome of a meta load: restored, or an honest fresh fallback. */
export type MetaLoadResult =
  | { status: 'restored'; state: MetaState }
  | {
      status: 'fresh';
      state: MetaState;
      /** Why the save could not be used. */
      reason: 'missing' | 'corrupt' | 'unsupported-version';
    };

/** The fresh meta state: zero counters, no unlocks beyond the default skin. */
export function createMetaState(): MetaState {
  return {
    counters: createAchievementCounters(),
    unlockedAchievements: [],
    daily: createDailyState(),
    unlockedSkins: [...resolveUnlockedSkins({
      unlockedAchievements: [],
      bestStreak: 0,
      questsCompleted: 0,
    })],
    selectedSkin: 'classic',
  };
}

/** The on-disk meta payload. */
interface MetaPayload {
  /** The schema version — a mismatch is rejected, never migrated blindly. */
  version: number;
  /** The lifetime counters. */
  counters: AchievementCounters;
  /** The unlocked achievement ids. */
  unlockedAchievements: string[];
  /** The daily loop state. */
  daily: DailyState;
  /** The unlocked skin ids. */
  unlockedSkins: string[];
  /** The selected skin id (or null). */
  selectedSkin: string | null;
  /** When the save was written (epoch ms). */
  savedAt: number;
}

function isFiniteNonNegativeInteger(v: unknown): v is number {
  return typeof v === 'number' && Number.isInteger(v) && v >= 0;
}

function isStringArray(v: unknown): v is string[] {
  return Array.isArray(v) && v.every((entry) => typeof entry === 'string');
}

/**
 * Validate a decoded payload. Returns the data when every field is present,
 * in range, and internally consistent: counters are non-negative integers,
 * day keys are well-formed (or null), achievement/skin ids are known, and
 * the selected skin is among the unlocked skins — a save that lies is
 * corrupt, not trusted.
 */
function validateMetaPayload(raw: unknown): MetaPayload | null {
  if (typeof raw !== 'object' || raw === null || Array.isArray(raw)) return null;
  const data = raw as Record<string, unknown>;
  if (data.version !== META_VERSION) return null;

  const counters = data.counters as Record<string, unknown> | undefined;
  if (typeof counters !== 'object' || counters === null || Array.isArray(counters)) return null;
  for (const field of ['runs', 'pets', 'levelUps', 'questsCompleted', 'bestStreak']) {
    if (!isFiniteNonNegativeInteger(counters[field])) return null;
  }

  if (!isStringArray(data.unlockedAchievements)) return null;
  if (!isStringArray(data.unlockedSkins)) return null;
  if (!(data.selectedSkin === null || typeof data.selectedSkin === 'string')) return null;
  if (!isFiniteNonNegativeInteger(data.savedAt)) return null;

  const daily = data.daily as Record<string, unknown> | undefined;
  if (typeof daily !== 'object' || daily === null || Array.isArray(daily)) return null;
  if (!(daily.lastActiveDay === null || isDayKey(daily.lastActiveDay))) return null;
  if (!isFiniteNonNegativeInteger(daily.streak)) return null;
  if (!isFiniteNonNegativeInteger(daily.bestStreak)) return null;
  const quests = daily.quests as Record<string, unknown> | undefined;
  if (typeof quests !== 'object' || quests === null || Array.isArray(quests)) return null;
  if (!(quests.day === null || isDayKey(quests.day))) return null;
  if (!isFiniteNonNegativeInteger(quests.runs)) return null;
  if (!isFiniteNonNegativeInteger(quests.pets)) return null;

  // Internal consistency: every persisted id must be known, and the
  // selection must be among the unlocked skins.
  for (const id of data.unlockedAchievements as string[]) {
    if (achievementById(id) === null) return null;
  }
  for (const id of data.unlockedSkins as string[]) {
    if (skinById(id) === null) return null;
  }
  if (
    data.selectedSkin !== null &&
    !(data.unlockedSkins as string[]).includes(data.selectedSkin as string)
  ) {
    return null;
  }
  return data as unknown as MetaPayload;
}

/** Decode a raw meta save string. Pure: null when corrupt or version-mismatched. */
export function decodeMeta(
  raw: string,
): { ok: true; data: MetaPayload } | { ok: false; reason: 'corrupt' | 'unsupported-version' } {
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return { ok: false, reason: 'corrupt' };
  }
  if (typeof parsed === 'object' && parsed !== null && !Array.isArray(parsed)) {
    const version = (parsed as Record<string, unknown>).version;
    if (version !== META_VERSION) return { ok: false, reason: 'unsupported-version' };
  }
  const data = validateMetaPayload(parsed);
  return data === null ? { ok: false, reason: 'corrupt' } : { ok: true, data };
}

/**
 * Load the meta state from the injected storage. Honest fallbacks:
 * - no save under the key           -> fresh state, reason 'missing'
 * - corrupt / inconsistent payload  -> fresh state, reason 'corrupt'
 * - unknown schema version          -> fresh state, reason 'unsupported-version'
 * A fresh fallback is NEVER fabricated unlocks, streaks or selections.
 */
export function loadMeta(storage: ProgressStorage, key: string = META_KEY): MetaLoadResult {
  const raw = storage.getItem(key);
  if (raw === null) {
    return { status: 'fresh', state: createMetaState(), reason: 'missing' };
  }
  const decoded = decodeMeta(raw);
  if (!decoded.ok) {
    return { status: 'fresh', state: createMetaState(), reason: decoded.reason };
  }
  const { data } = decoded;
  const state: MetaState = {
    counters: {
      runs: data.counters.runs,
      pets: data.counters.pets,
      levelUps: data.counters.levelUps,
      questsCompleted: data.counters.questsCompleted,
      bestStreak: data.counters.bestStreak,
    },
    unlockedAchievements: [...data.unlockedAchievements],
    daily: {
      lastActiveDay: data.daily.lastActiveDay,
      streak: data.daily.streak,
      bestStreak: data.daily.bestStreak,
      quests: {
        day: data.daily.quests.day,
        runs: data.daily.quests.runs,
        pets: data.daily.quests.pets,
      },
    },
    unlockedSkins: [...data.unlockedSkins],
    selectedSkin: data.selectedSkin,
  };
  return { status: 'restored', state };
}

/**
 * Persist the meta state to the injected storage under `key` (default
 * META_KEY). The payload records when it was written. Pure of side effects
 * beyond the single storage write.
 */
export function saveMeta(
  storage: ProgressStorage,
  state: MetaState,
  key: string = META_KEY,
): void {
  const data: MetaPayload = {
    version: META_VERSION,
    counters: { ...state.counters },
    unlockedAchievements: [...state.unlockedAchievements],
    daily: {
      lastActiveDay: state.daily.lastActiveDay,
      streak: state.daily.streak,
      bestStreak: state.daily.bestStreak,
      quests: { ...state.daily.quests },
    },
    unlockedSkins: [...state.unlockedSkins],
    selectedSkin: state.selectedSkin,
    savedAt: Date.now(),
  };
  storage.setItem(key, JSON.stringify(data));
}

/** Remove the meta save (e.g. when the user resets the meta layer). */
export function clearMeta(storage: ProgressStorage, key: string = META_KEY): void {
  storage.removeItem(key);
}

/** Wiring the scene provides so the meta session stays pure and testable. */
export interface MetaSessionOptions {
  /** The storage the meta save lives in (injected; localStorage in the app). */
  storage: ProgressStorage;
  /** The save key (defaults to META_KEY inside this module). */
  key?: string;
}

/** One award recorded through the meta session. */
export interface MetaAwardInput {
  /** Which award site fired: a completed work run or a care event. */
  kind: 'work' | 'care';
  /** The core state AFTER the event (the state predicates read it). */
  core: ProgressionCoreState;
  /** The core's honest outcome for the event (the counters read it). */
  outcome: CoreOutcome;
}

/** The honest report of one recorded award. */
export interface MetaAwardReport {
  /** The new meta state. */
  state: MetaState;
  /** The achievements this award newly unlocked (table order). */
  newlyUnlocked: readonly Achievement[];
  /** Quests completed by this award (0, 1 or 2). */
  questsCompletedNow: number;
  /** The streak after the award. */
  streak: number;
  /** Today's quest progress after the award. */
  quests: QuestProgressView;
}

/** A live meta session: load once, record awards, persist honestly. */
export interface MetaSession {
  /** The honest load result: restored, or fresh with the reason. */
  readonly load: MetaLoadResult;
  /** The current state (a fresh object per record; never mutated in place). */
  getState(): MetaState;
  /** Record one award (work run or care) with the core's honest outcome. */
  recordAward(input: MetaAwardInput, dayKey: string): MetaAwardReport;
  /** The boot daily check: a stale streak resets honestly (persists on change). */
  checkDay(dayKey: string): void;
  /** Select a skin: honest — unknown or locked skins are refused. */
  selectSkin(id: string): SkinSelectionResult;
  /** Persist the current state unconditionally (e.g. on dispose). */
  flush(): void;
}

/**
 * Create a meta session: loads the meta save once (honestly), then records
 * awards through the pure daily/achievement/skin modules and persists per
 * the policy above. The progression core is NEVER touched here — awards
 * arrive as the core's honest outcome.
 */
export function createMetaSession(options: MetaSessionOptions): MetaSession {
  const load = loadMeta(options.storage, options.key);
  let state = load.state;

  function persist(): void {
    saveMeta(options.storage, state, options.key);
  }

  /** Re-resolve the unlocked skins from the monotone unlock context: the
   * resolved set never shrinks, so the union with the persisted set is the
   * honest unlocked set (persisted order first, newly resolved appended). */
  function refreshUnlockedSkins(next: MetaState): MetaState {
    const resolved = resolveUnlockedSkins({
      unlockedAchievements: next.unlockedAchievements,
      bestStreak: next.counters.bestStreak,
      questsCompleted: next.counters.questsCompleted,
    });
    const merged = [...next.unlockedSkins];
    for (const id of resolved) {
      if (!merged.includes(id)) merged.push(id);
    }
    return { ...next, unlockedSkins: merged };
  }

  return {
    load,
    getState(): MetaState {
      return state;
    },
    recordAward(input: MetaAwardInput, dayKey: string): MetaAwardReport {
      // The daily module throws a RangeError on a malformed day key and
      // changes nothing — the honesty invariant carries through untouched.
      const dailyAward = recordActivity(state.daily, dayKey, input.kind === 'work' ? 'run' : 'pet');
      const counters: AchievementCounters = {
        ...countersFromOutcome(state.counters, input.outcome, input.kind),
        questsCompleted: state.counters.questsCompleted + dailyAward.questsCompletedNow,
        bestStreak: dailyAward.state.bestStreak,
      };
      const newlyUnlocked = newlyUnlockedAchievements(
        input.core,
        counters,
        state.unlockedAchievements,
      );
      let next: MetaState = {
        counters,
        unlockedAchievements: [
          ...state.unlockedAchievements,
          ...newlyUnlocked.map((achievement) => achievement.id),
        ],
        daily: dailyAward.state,
        unlockedSkins: state.unlockedSkins,
        selectedSkin: state.selectedSkin,
      };
      next = refreshUnlockedSkins(next);
      state = next;
      persist();
      return {
        state: next,
        newlyUnlocked,
        questsCompletedNow: dailyAward.questsCompletedNow,
        streak: dailyAward.streak,
        quests: dailyAward.quests,
      };
    },
    checkDay(dayKey: string): void {
      const daily = checkStaleDay(state.daily, dayKey);
      if (daily === state.daily) return; // unchanged — nothing to persist
      state = { ...state, daily };
      persist();
    },
    selectSkin(id: string): SkinSelectionResult {
      const result = setSkin(state.selectedSkin, id, state.unlockedSkins);
      if (!result.ok) return result;
      state = { ...state, selectedSkin: result.skin };
      persist();
      return result;
    },
    flush(): void {
      persist();
    },
  };
}