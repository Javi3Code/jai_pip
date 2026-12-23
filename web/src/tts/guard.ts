/**
 * Pure utterance guard (R4-001): tracks the current utterance generation and
 * its live playback handles so concurrent utterances can never orphan audio.
 * No DOM, no fetch — handles are `WavPlayback`-shaped, fully testable.
 *
 * Invariants: `begin()` stops ALL live handles and invalidates the previous
 * generation before any await; a stale token can never adopt a handle (the
 * caller stops the late one); `stopAll()` (toggle off) stops every live
 * handle and invalidates the generation so no continuation can resurrect.
 */

import type { WavPlayback } from './player.ts';

/** Opaque token identifying one utterance generation. */
export interface UtteranceToken {
  readonly generation: number;
}

/** The guard's surface: generation bookkeeping over live playback handles. */
export interface UtteranceGuard {
  /** Start a new generation: stop every live handle, invalidate the previous. */
  begin(): UtteranceToken;
  /** Stop every live handle and invalidate the current generation. */
  stopAll(): void;
  /** True while the token is still the current generation. */
  isCurrent(token: UtteranceToken): boolean;
  /** Register a live handle; false when the token is stale (caller stops it). */
  adopt(token: UtteranceToken, handle: WavPlayback): boolean;
  /** Drop the live handle of a generation that ended naturally (no stop). */
  release(token: UtteranceToken): void;
  /** Number of live handles (diagnostics and tests). */
  liveCount(): number;
}

export function createUtteranceGuard(): UtteranceGuard {
  let generation = 0;
  // Only the current generation can adopt, so the set holds current handles.
  const live = new Set<WavPlayback>();

  return {
    begin() {
      for (const handle of live) handle.stop();
      live.clear();
      generation += 1;
      return { generation };
    },
    stopAll() {
      for (const handle of live) handle.stop();
      live.clear();
      generation += 1;
    },
    isCurrent(token) {
      return token.generation === generation;
    },
    adopt(token, handle) {
      if (token.generation !== generation) return false;
      live.add(handle);
      return true;
    },
    release(token) {
      if (token.generation !== generation) return;
      live.clear();
    },
    liveCount() {
      return live.size;
    },
  };
}
