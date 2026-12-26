/**
 * Pure mood/emotional state machine (C2, S1: PIP is a living companion).
 *
 * Pure module: no DOM, no timers — `stepMood` is advanced with an explicit
 * `dt` by the caller (the same pattern as ./progression.ts and
 * ../mascot/eat.ts). Events set the mood; time decays it through the table
 * in ./constants.ts (`MOOD`).
 *
 * Transitions:
 *
 *   event 'work'    -> happy      (completed work lifts the spirit)
 *   event 'levelUp' -> excited    (a level-up is celebrated)
 *   event 'care'    -> love       (interaction/care)
 *   event 'neglect' -> sad        (only an event lifts it — never decays)
 *   event 'rest'    -> tired
 *
 *   decay: excited -> happy -> neutral -> sad (idle neglect)
 *          love    -> happy
 *          tired   -> neutral (recovered)
 *
 * Deterministic: the same (state, dt, events) sequence always yields the
 * same mood. `stepMood` cascades through as many decay transitions as the
 * elapsed time covers, carrying the leftover time into the final mood.
 */

import { MOOD } from './constants.ts';

/** The moods PIP can be in. */
export type Mood = 'happy' | 'neutral' | 'sad' | 'excited' | 'tired' | 'love';

/** The events that can move the mood. */
export type MoodEvent = 'work' | 'levelUp' | 'care' | 'neglect' | 'rest';

/** The mood state: the current mood plus seconds spent in it. */
export interface MoodState {
  /** The current mood. */
  mood: Mood;
  /** Seconds elapsed in the current mood (drives the decay). */
  moodTime: number;
}

/** The fresh mood: neutral, clock at zero. */
export const initialMoodState: MoodState = { mood: 'neutral', moodTime: 0 };

/** The mood an event sets. */
const EVENT_MOOD: Record<MoodEvent, Mood> = {
  work: 'happy',
  levelUp: 'excited',
  care: 'love',
  neglect: 'sad',
  rest: 'tired',
};

/** Seconds after which a mood decays to its next mood; null = never decays. */
function decayTarget(mood: Mood): { mood: Mood; seconds: number } | null {
  switch (mood) {
    case 'excited':
      return { mood: 'happy', seconds: MOOD.excitedToHappySeconds };
    case 'love':
      return { mood: 'happy', seconds: MOOD.loveToHappySeconds };
    case 'happy':
      return { mood: 'neutral', seconds: MOOD.happyToNeutralSeconds };
    case 'neutral':
      return { mood: 'sad', seconds: MOOD.neutralToSadSeconds };
    case 'tired':
      return { mood: 'neutral', seconds: MOOD.tiredToNeutralSeconds };
    case 'sad':
      return null; // sad never decays on its own — only an event lifts it
  }
}

/**
 * Apply a mood event. Pure: returns a fresh state with the clock reset.
 * The input state is never mutated.
 */
export function applyMoodEvent(_state: MoodState, event: MoodEvent): MoodState {
  return { mood: EVENT_MOOD[event], moodTime: 0 };
}

/**
 * Advance the mood machine by `dt` seconds. Pure: non-positive `dt` leaves
 * the state untouched. The elapsed time cascades through every decay
 * transition it covers (e.g. a long idle tick walks excited -> happy ->
 * neutral -> sad), with the leftover time carried into the final mood.
 * Sad is terminal for decay, so the cascade always terminates.
 */
export function stepMood(state: MoodState, dt: number): MoodState {
  if (dt <= 0) return state;
  let mood = state.mood;
  let moodTime = state.moodTime + dt;
  for (;;) {
    const target = decayTarget(mood);
    if (target === null || moodTime < target.seconds) break;
    moodTime -= target.seconds;
    mood = target.mood;
  }
  return { mood, moodTime };
}