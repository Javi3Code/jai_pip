/**
 * The React hook that wires the meta layer into the app (Slice D): loads
 * the meta save once (honestly — a missing, corrupt or version-mismatched
 * save falls back to a fresh meta state with its reason), runs the boot
 * daily check (a stale streak resets honestly after the load), holds the
 * `MetaState`, and records the two award sites' outcomes through the pure
 * meta session (./meta.ts).
 *
 * The heavy lifting is pure and tested (./meta.ts + ./daily.ts +
 * ./achievements.ts + ../mascot/skins.ts); this hook is the thin React
 * wrapper — the same split as ./useProgression.ts.
 *
 * Honesty invariants:
 * - The state shown is the real meta state; nothing is fabricated.
 * - When localStorage is unavailable the meta layer still runs in memory
 *   and `persisted` is false — the UI can say so, never claim a save that
 *   does not exist.
 * - The day key comes from the real clock at call time (the pure modules
 *   never read a clock themselves).
 */

import { useCallback, useState } from 'react';

import type { CoreOutcome, ProgressionCoreState } from './core.ts';
import { dayKeyFromDate, questProgress, type QuestProgressView } from './daily.ts';
import {
  createMetaSession,
  type MetaAwardReport,
  type MetaLoadResult,
  type MetaState,
} from './meta.ts';
import { createBrowserStorage, type ProgressStorage } from './save.ts';
import type { SkinSelectionResult } from '../mascot/skins.ts';
import { createMemoryStorage } from './useProgression.ts';

/** The meta picture the presentation layer consumes. */
export interface MetaView {
  /** The real meta state (counters, unlocks, daily loop, skin). */
  state: MetaState;
  /** The honest load result: restored, or fresh with the reason. */
  load: MetaLoadResult;
  /** False when storage is unavailable — the meta layer runs in memory only. */
  persisted: boolean;
  /** Today's quest progress (derived from the real state + today's key). */
  quests: QuestProgressView;
  /** Record a completed-work award (the runSend site) with the core's outcome. */
  recordWork(core: ProgressionCoreState, outcome: CoreOutcome): MetaAwardReport;
  /** Record a care award (the handlePet site) with the core's outcome. */
  recordCare(core: ProgressionCoreState, outcome: CoreOutcome): MetaAwardReport;
  /** Select a skin: honest — unknown or locked skins are refused. */
  selectSkin(id: string): SkinSelectionResult;
}

/**
 * Boot once per component instance: pick the storage (honestly), load the
 * meta save, create the session, and run the boot daily check — a stale
 * streak resets to zero honestly right after the load (the daily check
 * hooks into the boot, after the save is loaded).
 */
export function useMeta(): MetaView {
  const [boot] = useState(() => {
    let storage: ProgressStorage;
    let persisted = true;
    try {
      storage = createBrowserStorage();
    } catch {
      storage = createMemoryStorage();
      persisted = false;
    }
    const session = createMetaSession({ storage });
    session.checkDay(dayKeyFromDate(new Date()));
    return { session, persisted };
  });

  const [state, setState] = useState(() => boot.session.getState());

  const record = useCallback(
    (kind: 'work' | 'care', core: ProgressionCoreState, outcome: CoreOutcome): MetaAwardReport => {
      const report = boot.session.recordAward(
        { kind, core, outcome },
        dayKeyFromDate(new Date()),
      );
      setState(report.state);
      return report;
    },
    [boot],
  );

  const recordWork = useCallback(
    (core: ProgressionCoreState, outcome: CoreOutcome) => record('work', core, outcome),
    [record],
  );
  const recordCare = useCallback(
    (core: ProgressionCoreState, outcome: CoreOutcome) => record('care', core, outcome),
    [record],
  );

  const selectSkin = useCallback(
    (id: string): SkinSelectionResult => {
      const result = boot.session.selectSkin(id);
      if (result.ok) setState(boot.session.getState());
      return result;
    },
    [boot],
  );

  return {
    state,
    load: boot.session.load,
    persisted: boot.persisted,
    quests: questProgress(state.daily, dayKeyFromDate(new Date())),
    recordWork,
    recordCare,
    selectSkin,
  };
}