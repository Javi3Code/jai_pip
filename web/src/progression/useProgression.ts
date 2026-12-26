/**
 * The React hook that wires the progression core into the app (Slice C
 * presentation): loads the save once (honestly — a missing, corrupt or
 * version-mismatched save falls back to a fresh state with its reason),
 * holds the `ProgressionCoreState`, applies events through the untouched
 * core session (./session.ts), drives the mood decay clock and exposes the
 * derived level / mood / bond picture for the mascot and the indicator.
 *
 * The heavy lifting is pure and tested (./session.ts + the core); this hook
 * is the thin React wrapper — the same split as the rest of the app (the
 * pure machines are unit-tested, the DOM wiring is thin by design).
 *
 * Honesty invariants:
 * - The state shown is the real core state; nothing is fabricated.
 * - When localStorage is unavailable the progression still runs in memory
 *   and `persisted` is false — the UI can say so, never claim a save that
 *   does not exist.
 * - The decay clock reports the TRUE elapsed time (a backgrounded tab's
 *   throttled interval still ticks with the real dt, capped at an hour), so
 *   mood decays honestly while the app is idle.
 */

import { useCallback, useEffect, useState } from 'react';

import type { Mood } from './mood.ts';
import { bondProgress, type BondProgress } from './bond.ts';
import type { CoreEvent, CoreOutcome, ProgressionCoreState } from './core.ts';
import { levelProgress, type LevelProgress } from './progression.ts';
import { createBrowserStorage, type LoadResult, type ProgressStorage } from './save.ts';
import { createProgressionSession, WORK_XP_PER_RUN } from './session.ts';

/** The progression picture the presentation layer consumes. */
export interface ProgressionView {
  /** The real core state (XP/levels + mood + bond). */
  state: ProgressionCoreState;
  /** The derived level progress (the indicator's source). */
  level: LevelProgress;
  /** The current mood (drives the mascot's face). */
  mood: Mood;
  /** The derived bond picture (tier, points, progress). */
  bond: BondProgress;
  /** The honest load result: restored, or fresh with the reason. */
  load: LoadResult;
  /** False when storage is unavailable — progression runs in memory only. */
  persisted: boolean;
  /** Award the completed-work XP (a session/prompt run completed). */
  completedWork(): CoreOutcome;
  /** A care/interaction event (petting): love mood + bond growth. */
  care(): CoreOutcome;
  /** A neglect event: the mood sinks to sad. */
  neglect(): CoreOutcome;
  /** A rest event: the mood becomes tired. */
  rest(): CoreOutcome;
}

/**
 * In-memory fallback storage for when localStorage is unavailable (private
 * mode, restricted contexts). The progression still runs; `persisted`
 * reports false so the UI never claims a save that does not exist. Shared
 * with the meta hook (./useMeta.ts) so both layers fall back identically.
 */
export function createMemoryStorage(): ProgressStorage {
  const map = new Map<string, string>();
  return {
    getItem: (key) => map.get(key) ?? null,
    setItem: (key, value) => void map.set(key, value),
    removeItem: (key) => void map.delete(key),
  };
}

/** Cap on one tick's dt, in seconds: a long-hidden tab decays mood honestly, never absurdly. */
const MAX_TICK_SECONDS = 3600;

/** The decay clock period, in milliseconds. */
const TICK_INTERVAL_MS = 1000;

export function useProgression(): ProgressionView {
  // Boot once per component instance: pick the storage (honestly), load the
  // save, create the session. StrictMode's double render creates a throwaway
  // session at most — loads never write, so nothing is lost or duplicated.
  const [boot] = useState(() => {
    let storage: ProgressStorage;
    let persisted = true;
    try {
      storage = createBrowserStorage();
    } catch {
      storage = createMemoryStorage();
      persisted = false;
    }
    return { session: createProgressionSession({ storage }), persisted };
  });

  const [state, setState] = useState(() => boot.session.getState());

  // The decay clock: drive {type:'tick', dt} from real elapsed time so the
  // mood decays while the app is idle. Only a mood change re-renders — the
  // decay clock itself is internal to the session (and persisted on drift).
  useEffect(() => {
    let last = performance.now();
    const id = window.setInterval(() => {
      const now = performance.now();
      const dt = Math.min((now - last) / 1000, MAX_TICK_SECONDS);
      last = now;
      const outcome = boot.session.apply({ type: 'tick', dt });
      if (outcome.moodChanged) setState(outcome.state);
    }, TICK_INTERVAL_MS);
    return () => window.clearInterval(id);
  }, [boot]);

  const apply = useCallback(
    (event: CoreEvent): CoreOutcome => {
      const outcome = boot.session.apply(event);
      setState(outcome.state);
      return outcome;
    },
    [boot],
  );

  const completedWork = useCallback(
    () => apply({ type: 'completedWork', xp: WORK_XP_PER_RUN }),
    [apply],
  );
  const care = useCallback(() => apply({ type: 'care' }), [apply]);
  const neglect = useCallback(() => apply({ type: 'neglect' }), [apply]);
  const rest = useCallback(() => apply({ type: 'rest' }), [apply]);

  return {
    state,
    level: levelProgress(state.progression),
    mood: state.mood.mood,
    bond: bondProgress(state.bond),
    load: boot.session.load,
    persisted: boot.persisted,
    completedWork,
    care,
    neglect,
    rest,
  };
}