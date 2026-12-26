// Unit tests for the pure mood/emotional state machine (C2, S1).
// Deterministic: events set the mood; time decays it through the table in
// ./constants.ts. No DOM, no timers, no side effects.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { applyMoodEvent, initialMoodState, stepMood, type MoodState } from './mood.ts';
import { MOOD } from './constants.ts';

/** Helper: advance the machine by `seconds` in one step. */
function advance(state: MoodState, seconds: number): MoodState {
  return stepMood(state, seconds);
}

test('the fresh mood is neutral', () => {
  assert.equal(initialMoodState.mood, 'neutral');
  assert.equal(initialMoodState.moodTime, 0);
});

test('each event sets its mood and resets the mood clock', () => {
  assert.equal(applyMoodEvent(initialMoodState, 'work').mood, 'happy');
  assert.equal(applyMoodEvent(initialMoodState, 'levelUp').mood, 'excited');
  assert.equal(applyMoodEvent(initialMoodState, 'care').mood, 'love');
  assert.equal(applyMoodEvent(initialMoodState, 'neglect').mood, 'sad');
  assert.equal(applyMoodEvent(initialMoodState, 'rest').mood, 'tired');
  for (const event of ['work', 'levelUp', 'care', 'neglect', 'rest'] as const) {
    assert.equal(applyMoodEvent({ mood: 'sad', moodTime: 999 }, event).moodTime, 0);
  }
});

test('excited decays to happy after the excited window', () => {
  const excited = applyMoodEvent(initialMoodState, 'levelUp');
  assert.equal(advance(excited, MOOD.excitedToHappySeconds - 0.5).mood, 'excited');
  const after = advance(excited, MOOD.excitedToHappySeconds + 0.1);
  assert.equal(after.mood, 'happy');
  assert.ok(after.moodTime >= 0, 'the leftover time carries into the new mood');
});

test('love decays to happy after the love window', () => {
  const love = applyMoodEvent(initialMoodState, 'care');
  assert.equal(advance(love, MOOD.loveToHappySeconds - 0.5).mood, 'love');
  assert.equal(advance(love, MOOD.loveToHappySeconds + 0.1).mood, 'happy');
});

test('happy decays to neutral after the calm window', () => {
  const happy = applyMoodEvent(initialMoodState, 'work');
  assert.equal(advance(happy, MOOD.happyToNeutralSeconds - 0.5).mood, 'happy');
  assert.equal(advance(happy, MOOD.happyToNeutralSeconds + 0.1).mood, 'neutral');
});

test('idle neutral decays to sad after the neglect window', () => {
  assert.equal(advance(initialMoodState, MOOD.neutralToSadSeconds - 0.5).mood, 'neutral');
  assert.equal(advance(initialMoodState, MOOD.neutralToSadSeconds + 0.1).mood, 'sad');
});

test('tired recovers to neutral after the rest window', () => {
  const tired = applyMoodEvent(initialMoodState, 'rest');
  assert.equal(advance(tired, MOOD.tiredToNeutralSeconds - 0.5).mood, 'tired');
  assert.equal(advance(tired, MOOD.tiredToNeutralSeconds + 0.1).mood, 'neutral');
});

test('sad never decays on its own — only an event lifts it', () => {
  const sad = applyMoodEvent(initialMoodState, 'neglect');
  const after = advance(sad, 100_000);
  assert.equal(after.mood, 'sad');
  assert.equal(applyMoodEvent(sad, 'work').mood, 'happy');
});

test('stepMood with non-positive dt leaves the state untouched', () => {
  const state = applyMoodEvent(initialMoodState, 'work');
  assert.deepEqual(stepMood(state, 0), state);
  assert.deepEqual(stepMood(state, -5), state);
});

test('stepMood never mutates the input state', () => {
  const state = applyMoodEvent(initialMoodState, 'levelUp');
  stepMood(state, 1000);
  assert.equal(state.mood, 'excited');
  assert.equal(state.moodTime, 0);
});