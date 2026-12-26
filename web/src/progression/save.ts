/**
 * Persistent local save for the progression core (C5, S8/S10: progression
 * persists across sessions; the local installation is gitignored).
 *
 * The storage is INJECTABLE: `loadCore`/`saveCore` take a `ProgressStorage`
 * (the getItem/setItem/removeItem subset of localStorage), so the module is
 * unit-testable with a fake storage and the default browser implementation
 * (localStorage, which Electron persists per-app across restarts) is just
 * one adapter. No save data is ever committed — the payload lives only in
 * the injected storage.
 *
 * HONESTY INVARIANT (load-bearing): a missing, corrupt, or version-mismatched
 * save falls back to a FRESH state honestly, reported via the `reason` on
 * the load result. The save layer never fabricates or repairs progression —
 * a save whose level contradicts its XP, or whose fields are out of range,
 * is rejected as corrupt, not trusted.
 */

import { applyCoreEvent, createCoreState, type ProgressionCoreState } from './core.ts';
import { levelFromXp } from './progression.ts';
import { BOND, SAVE_KEY, SAVE_VERSION } from './constants.ts';
import type { Mood } from './mood.ts';

/** The storage subset the save layer needs (localStorage satisfies it). */
export interface ProgressStorage {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
  removeItem(key: string): void;
}

/** The browser adapter: wraps `globalThis.localStorage`. */
export function createBrowserStorage(): ProgressStorage {
  const ls = globalThis.localStorage;
  if (!ls) throw new Error('createBrowserStorage: localStorage is not available');
  return {
    getItem: (key) => ls.getItem(key),
    setItem: (key, value) => ls.setItem(key, value),
    removeItem: (key) => ls.removeItem(key),
  };
}

/** The on-disk save payload. */
export interface SaveData {
  /** The schema version — a mismatch is rejected, never migrated blindly. */
  version: number;
  /** Total XP. */
  xp: number;
  /** The level (must agree with `xp` under the curve). */
  level: number;
  /** The current mood. */
  mood: Mood;
  /** Seconds spent in the current mood. */
  moodTime: number;
  /** Bond points. */
  bond: number;
  /** When the save was written (epoch ms). */
  savedAt: number;
}

/** The outcome of a load: restored, or an honest fresh fallback. */
export type LoadResult =
  | { status: 'restored'; state: ProgressionCoreState }
  | {
      status: 'fresh';
      state: ProgressionCoreState;
      /** Why the save could not be used. */
      reason: 'missing' | 'corrupt' | 'unsupported-version';
    };

const MOODS: readonly Mood[] = ['happy', 'neutral', 'sad', 'excited', 'tired', 'love'];

function isFiniteNonNegative(v: unknown): v is number {
  return typeof v === 'number' && Number.isFinite(v) && v >= 0;
}

/**
 * Validate a decoded payload. Returns the data when every field is present,
 * in range, and internally consistent (the level must equal the level the
 * curve derives from the XP — a save that lies is corrupt, not trusted).
 */
function validateSaveData(raw: unknown): SaveData | null {
  if (typeof raw !== 'object' || raw === null || Array.isArray(raw)) return null;
  const data = raw as Record<string, unknown>;
  if (data.version !== SAVE_VERSION) return null;
  if (!isFiniteNonNegative(data.xp)) return null;
  if (!isFiniteNonNegative(data.moodTime)) return null;
  if (!isFiniteNonNegative(data.bond) || data.bond > BOND.max) return null;
  if (!isFiniteNonNegative(data.savedAt)) return null;
  if (typeof data.mood !== 'string' || !MOODS.includes(data.mood as Mood)) return null;
  if (typeof data.level !== 'number' || !Number.isInteger(data.level) || data.level < 1) return null;
  if (data.level !== levelFromXp(data.xp)) return null;
  return data as unknown as SaveData;
}

/** Decode a raw save string. Pure: null when corrupt or version-mismatched. */
export function decodeSave(raw: string): { ok: true; data: SaveData } | { ok: false; reason: 'corrupt' | 'unsupported-version' } {
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return { ok: false, reason: 'corrupt' };
  }
  if (typeof parsed === 'object' && parsed !== null && !Array.isArray(parsed)) {
    const version = (parsed as Record<string, unknown>).version;
    if (version !== SAVE_VERSION) return { ok: false, reason: 'unsupported-version' };
  }
  const data = validateSaveData(parsed);
  return data === null ? { ok: false, reason: 'corrupt' } : { ok: true, data };
}

/**
 * Load the progression from the injected storage. Honest fallbacks:
 * - no save under the key           -> fresh state, reason 'missing'
 * - corrupt / inconsistent payload  -> fresh state, reason 'corrupt'
 * - unknown schema version          -> fresh state, reason 'unsupported-version'
 * A fresh fallback is NEVER fabricated progression.
 */
export function loadCore(storage: ProgressStorage, key: string = SAVE_KEY): LoadResult {
  const raw = storage.getItem(key);
  if (raw === null) {
    return { status: 'fresh', state: createCoreState(), reason: 'missing' };
  }
  const decoded = decodeSave(raw);
  if (!decoded.ok) {
    return { status: 'fresh', state: createCoreState(), reason: decoded.reason };
  }
  const { data } = decoded;
  const state: ProgressionCoreState = {
    progression: { xp: data.xp, level: data.level },
    mood: { mood: data.mood, moodTime: data.moodTime },
    bond: { points: data.bond },
  };
  return { status: 'restored', state };
}

/**
 * Persist the progression to the injected storage under `key` (default
 * SAVE_KEY). The payload records when it was written. Pure of side effects
 * beyond the single storage write.
 */
export function saveCore(storage: ProgressStorage, state: ProgressionCoreState, key: string = SAVE_KEY): void {
  const data: SaveData = {
    version: SAVE_VERSION,
    xp: state.progression.xp,
    level: state.progression.level,
    mood: state.mood.mood,
    moodTime: state.mood.moodTime,
    bond: state.bond.points,
    savedAt: Date.now(),
  };
  storage.setItem(key, JSON.stringify(data));
}

/** Remove the save (e.g. when the user resets progression). */
export function clearCore(storage: ProgressStorage, key: string = SAVE_KEY): void {
  storage.removeItem(key);
}

/** Re-exported so consumers can drive a loaded state without extra imports. */
export { applyCoreEvent, createCoreState };