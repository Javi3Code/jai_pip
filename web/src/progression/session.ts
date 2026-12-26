/**
 * Progression session orchestrator: the honest bridge between the untouched
 * progression core (./core.ts, ./save.ts) and the presentation layer.
 *
 * Pure module: NO DOM, no timers, no React — the storage is injected (the
 * same pattern as ./save.ts), so the whole load/apply/persist flow is
 * unit-testable with a fake storage. The React hook (./useProgression.ts) is
 * a thin wrapper: it owns the React state and the clock, this module owns
 * the state transitions and the persist policy.
 *
 * Persist policy (honest, never noisy):
 * - A save is written as soon as a save-relevant field changes (XP, level,
 *   mood, bond points) — progression is never lost between events.
 * - Mood-time drift (the decay clock) is persisted only once it crosses a
 *   threshold, so idle ticks do not write localStorage every second.
 * - A rejected event (invalid XP) throws and writes nothing.
 */

import { applyCoreEvent, type CoreEvent, type CoreOutcome, type ProgressionCoreState } from './core.ts';
import { loadCore, saveCore, type LoadResult, type ProgressStorage } from './save.ts';

/**
 * XP granted per completed session/prompt run. Product decision: a fixed,
 * honest amount — completed work is the care-and-progression loop's feed,
 * and a flat grant never fabricates progression from run content. With the
 * core curve (level 2 at 100 XP) a level-up lands every four runs early on.
 */
export const WORK_XP_PER_RUN = 25;

/** Mood-time drift (seconds) that forces a persist, throttling idle writes. */
const PERSIST_MOODTIME_DRIFT_SECONDS = 30;

/** Wiring the scene provides so the session stays pure and testable. */
export interface ProgressionSessionOptions {
  /** The storage the save lives in (injected; localStorage in the app). */
  storage: ProgressStorage;
  /** The save key (defaults to SAVE_KEY inside ./save.ts). */
  key?: string;
}

/** A live progression session: load once, apply events, persist honestly. */
export interface ProgressionSession {
  /** The honest load result: restored, or fresh with the reason. */
  readonly load: LoadResult;
  /** The current state (a fresh object per event; never mutated in place). */
  getState(): ProgressionCoreState;
  /** Apply one core event: returns the honest outcome and persists as needed. */
  apply(event: CoreEvent): CoreOutcome;
  /** Persist the current state unconditionally (e.g. on dispose). */
  flush(): void;
}

/** The fields a save payload records — the persist-relevant state. */
interface PersistedSnapshot {
  xp: number;
  level: number;
  mood: string;
  bond: number;
  moodTime: number;
}

function snapshotOf(state: ProgressionCoreState): PersistedSnapshot {
  return {
    xp: state.progression.xp,
    level: state.progression.level,
    mood: state.mood.mood,
    bond: state.bond.points,
    moodTime: state.mood.moodTime,
  };
}

/** True when anything but the decay clock changed since the last persist. */
function relevantFieldsChanged(before: PersistedSnapshot, after: PersistedSnapshot): boolean {
  return (
    before.xp !== after.xp ||
    before.level !== after.level ||
    before.mood !== after.mood ||
    before.bond !== after.bond
  );
}

/**
 * Create a session: loads the save once (honestly — a missing, corrupt or
 * version-mismatched save falls back to a fresh state with its reason), then
 * applies events through the untouched core and persists per the policy
 * above.
 */
export function createProgressionSession(options: ProgressionSessionOptions): ProgressionSession {
  const load = loadCore(options.storage, options.key);
  let state = load.state;
  let persisted = snapshotOf(state);

  function persist(): void {
    saveCore(options.storage, state, options.key);
    persisted = snapshotOf(state);
  }

  return {
    load,
    getState(): ProgressionCoreState {
      return state;
    },
    apply(event: CoreEvent): CoreOutcome {
      // A rejected event (invalid XP) throws here and changes nothing —
      // the core's honesty invariant carries through untouched.
      const outcome = applyCoreEvent(state, event);
      state = outcome.state;
      const now = snapshotOf(state);
      if (
        relevantFieldsChanged(persisted, now) ||
        now.moodTime - persisted.moodTime >= PERSIST_MOODTIME_DRIFT_SECONDS
      ) {
        persist();
      }
      return outcome;
    },
    flush(): void {
      persist();
    },
  };
}