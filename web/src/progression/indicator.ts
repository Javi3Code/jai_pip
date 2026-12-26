/**
 * The XP/level indicator (C1 presentation): the honest display derivation
 * from the core's level progress, plus the rack gadget factory that mounts
 * it on the slot contract (./../rack/registry.ts, frozen API).
 *
 * Pure module: NO DOM, no React — `indicatorView` derives the display
 * strings and the bar ratio from a `LevelProgress` (the core's own public
 * API; the curve is never re-derived here), and the factory builds the
 * `GadgetMount` the scene registers. The DOM wiring in App.tsx is thin and
 * untested by design (same split as the session gadgets).
 *
 * Honesty invariant: the indicator shows the REAL level and the REAL XP —
 * never a fabricated number, never a fake bar. At the max level it says MAX
 * instead of pretending there is more to earn.
 */

import type { GadgetMount } from '../rack/registry.ts';
import type { LevelProgress } from './progression.ts';

/** The slot id the progression indicator mounts under. */
export const PROGRESSION_GADGET_ID = 'progression';

/** The honest display picture of the XP/level indicator. */
export interface IndicatorView {
  /** The level badge: "LV 3", or "MAX" at the capped level. */
  levelLabel: string;
  /** The XP readout: "40 / 120 XP", or a max-level note. */
  xpLabel: string;
  /** The XP bar fill, 0..1 (1 at the max level). */
  ratio: number;
  /** True when the level is capped. */
  atMaxLevel: boolean;
  /** The accessible label carrying the same honest numbers. */
  ariaLabel: string;
}

/**
 * Derive the indicator picture from the core's level progress. Pure: the
 * numbers come from the core, never from here.
 */
export function indicatorView(level: LevelProgress): IndicatorView {
  const atMaxLevel = level.atMaxLevel;
  const levelLabel = atMaxLevel ? 'MAX' : `LV ${level.level}`;
  const xpLabel = atMaxLevel
    ? 'max level reached'
    : `${level.xpIntoLevel} / ${level.xpNeeded} XP`;
  const ariaLabel = atMaxLevel
    ? `Level ${level.level}, max level reached`
    : `Level ${level.level}, ${level.xpIntoLevel} of ${level.xpNeeded} XP to level ${level.level + 1}`;
  return { levelLabel, xpLabel, ratio: level.ratio, atMaxLevel, ariaLabel };
}

/** Wiring the scene provides so the gadget stays pure and testable. */
export interface ProgressionGadgetOptions {
  /** Toggle the progression detail popover (bond / mood / evolution). */
  toggleDetails: () => void;
  /** Honest failure channel: the shell renders the message. */
  reportFailure: (error: string) => void;
}

/**
 * Build the progression indicator gadget mount for the rack slot contract.
 * `onPress` toggles the detail popover; a throwing toggler reports an
 * honest failure naming the component, never a silent no-op.
 */
export function createProgressionGadget(options: ProgressionGadgetOptions): GadgetMount {
  return {
    id: PROGRESSION_GADGET_ID,
    label: 'Level',
    icon: 'star',
    onPress: () => {
      try {
        options.toggleDetails();
      } catch (err) {
        const detail = err instanceof Error ? err.message : String(err);
        options.reportFailure(`progression gadget: ${detail}`);
      }
    },
  };
}