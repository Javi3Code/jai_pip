/**
 * Pure bonding/affinity model (C6, S1: PIP is a companion you grow close
 * to). Bond points grow with interaction and care and clamp at the max —
 * they never decay on their own and never exceed the cap.
 *
 * Pure module: no DOM, no side effects (the same pattern as ./mood.ts).
 * Tiers are derived from the thresholds in ./constants.ts (`BOND`).
 */

import { BOND } from './constants.ts';

/** The bond state: accumulated affinity points. */
export interface BondState {
  /** Bond points, 0..BOND.max. */
  points: number;
}

/** The events that grow the bond. */
export type BondEvent = 'care' | 'work' | 'levelUp';

/** The derived bond picture for indicator-style consumers. */
export interface BondProgress {
  /** Current bond points. */
  points: number;
  /** The bond cap. */
  max: number;
  /** The current tier index (0 = stranger). */
  tier: number;
  /** The current tier's display name. */
  tierName: string;
  /** Points / max, 0..1. */
  ratio: number;
  /** Points still needed for the next tier, or null at the top tier. */
  toNextTier: number | null;
}

/** The fresh bond: zero points. */
export function createBondState(): BondState {
  return { points: 0 };
}

/** The bond points each event grants. */
const EVENT_GAIN: Record<BondEvent, number> = {
  care: BOND.careGain,
  work: BOND.workGain,
  levelUp: BOND.levelUpGain,
};

/**
 * Apply a bond event. Pure: growth clamps at BOND.max and the input state
 * is never mutated.
 */
export function applyBondEvent(state: BondState, event: BondEvent): BondState {
  return { points: Math.min(BOND.max, state.points + EVENT_GAIN[event]) };
}

/** Derive the tier picture for the current bond. Pure. */
export function bondProgress(state: BondState): BondProgress {
  let tier = 0;
  for (let i = 0; i < BOND.tiers.length; i++) {
    if (state.points >= BOND.tiers[i]) tier = i;
  }
  const nextTier = tier + 1 < BOND.tiers.length ? BOND.tiers[tier + 1] : null;
  return {
    points: state.points,
    max: BOND.max,
    tier,
    tierName: BOND.tierNames[tier],
    ratio: state.points / BOND.max,
    toNextTier: nextTier === null ? null : nextTier - state.points,
  };
}