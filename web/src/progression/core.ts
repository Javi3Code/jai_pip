/**
 * The unified progression core: XP/levels (C1) + mood (C2) + bonding (C6)
 * behind ONE deterministic event entry point, so the presentation layer and
 * the save layer consume a single state and a single reducer.
 *
 * Pure module: no DOM, no storage, no timers — the same pattern as
 * ./progression.ts. Every observable effect of an event is reported in the
 * `CoreOutcome` (XP gained, level-up, mood change) so consumers never guess
 * and never fabricate progression.
 *
 * Honesty invariant: an event only ever reports what actually happened —
 * invalid XP amounts throw (RangeError) and leave the state untouched.
 */

import { awardXp, createProgressionState, type ProgressionState } from './progression.ts';
import { applyMoodEvent, initialMoodState, stepMood, type MoodState } from './mood.ts';
import { applyBondEvent, createBondState, type BondState } from './bond.ts';

/** The full progression state: XP/levels + mood + bond. */
export interface ProgressionCoreState {
  /** The XP/level model. */
  progression: ProgressionState;
  /** The mood machine. */
  mood: MoodState;
  /** The bonding model. */
  bond: BondState;
}

/** The events the core accepts. */
export type CoreEvent =
  /** A completed session/prompt run: XP accrues from the work done. */
  | { type: 'completedWork'; xp: number }
  /** A care/interaction event (petting, playing): love mood + bond growth. */
  | { type: 'care' }
  /** Neglect: the mood sinks to sad. */
  | { type: 'neglect' }
  /** Rest: the mood becomes tired (and recovers on its own). */
  | { type: 'rest' }
  /** Advance the mood decay by `dt` seconds (no XP or bond change). */
  | { type: 'tick'; dt: number };

/** What actually happened for one event — the honest report. */
export interface CoreOutcome {
  /** The new state (a fresh object; the input is never mutated). */
  state: ProgressionCoreState;
  /** XP awarded by this event (0 for non-work events). */
  xpGained: number;
  /** True when this event crossed a level threshold. */
  leveledUp: boolean;
  /** The level before the event. */
  previousLevel: number;
  /** The level after the event. */
  newLevel: number;
  /** True when the mood changed as a result of this event. */
  moodChanged: boolean;
}

/** The fresh core state: level 1, zero XP, neutral mood, zero bond. */
export function createCoreState(): ProgressionCoreState {
  return {
    progression: createProgressionState(),
    mood: { ...initialMoodState },
    bond: createBondState(),
  };
}

/**
 * Apply one core event. Pure: returns the new state plus an honest report.
 * Invalid XP amounts throw a RangeError and change nothing.
 */
export function applyCoreEvent(state: ProgressionCoreState, event: CoreEvent): CoreOutcome {
  const previousLevel = state.progression.level;
  switch (event.type) {
    case 'completedWork': {
      const award = awardXp(state.progression, event.xp);
      const moodEvent = award.leveledUp ? 'levelUp' : 'work';
      const mood = applyMoodEvent(state.mood, moodEvent);
      let bond = applyBondEvent(state.bond, 'work');
      if (award.leveledUp) bond = applyBondEvent(bond, 'levelUp');
      return {
        state: { progression: award.state, mood, bond },
        xpGained: award.xpGained,
        leveledUp: award.leveledUp,
        previousLevel,
        newLevel: award.state.level,
        moodChanged: mood.mood !== state.mood.mood,
      };
    }
    case 'care': {
      const mood = applyMoodEvent(state.mood, 'care');
      const bond = applyBondEvent(state.bond, 'care');
      return {
        state: { progression: state.progression, mood, bond },
        xpGained: 0,
        leveledUp: false,
        previousLevel,
        newLevel: previousLevel,
        moodChanged: mood.mood !== state.mood.mood,
      };
    }
    case 'neglect': {
      const mood = applyMoodEvent(state.mood, 'neglect');
      return {
        state: { progression: state.progression, mood, bond: state.bond },
        xpGained: 0,
        leveledUp: false,
        previousLevel,
        newLevel: previousLevel,
        moodChanged: mood.mood !== state.mood.mood,
      };
    }
    case 'rest': {
      const mood = applyMoodEvent(state.mood, 'rest');
      return {
        state: { progression: state.progression, mood, bond: state.bond },
        xpGained: 0,
        leveledUp: false,
        previousLevel,
        newLevel: previousLevel,
        moodChanged: mood.mood !== state.mood.mood,
      };
    }
    case 'tick': {
      const mood = stepMood(state.mood, event.dt);
      return {
        state: { progression: state.progression, mood, bond: state.bond },
        xpGained: 0,
        leveledUp: false,
        previousLevel,
        newLevel: previousLevel,
        moodChanged: mood.mood !== state.mood.mood,
      };
    }
  }
}