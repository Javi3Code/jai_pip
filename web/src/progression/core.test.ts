// Unit tests for the unified progression core (C1+C2+C6 combined behind one
// event entry point). Deterministic and pure: every observable effect of an
// event is reported in the outcome so the presentation layer never guesses.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { applyCoreEvent, createCoreState, type CoreEvent } from './core.ts';
import { BOND, XP } from './constants.ts';

test('a fresh core state is level 1, zero XP, neutral mood, zero bond', () => {
  const state = createCoreState();
  assert.deepEqual(state.progression, { xp: 0, level: 1 });
  assert.equal(state.mood.mood, 'neutral');
  assert.equal(state.bond.points, 0);
});

test('completedWork accrues XP, lifts the mood to happy and grows the bond', () => {
  const outcome = applyCoreEvent(createCoreState(), { type: 'completedWork', xp: 40 });
  assert.equal(outcome.state.progression.xp, 40);
  assert.equal(outcome.state.progression.level, 1);
  assert.equal(outcome.xpGained, 40);
  assert.equal(outcome.leveledUp, false);
  assert.equal(outcome.newLevel, 1);
  assert.equal(outcome.moodChanged, true);
  assert.equal(outcome.state.mood.mood, 'happy');
  assert.equal(outcome.state.bond.points, BOND.workGain);
});

test('completedWork that crosses a threshold levels up: excited mood + level-up bond gain', () => {
  const outcome = applyCoreEvent(createCoreState(), { type: 'completedWork', xp: 100 });
  assert.equal(outcome.leveledUp, true);
  assert.equal(outcome.previousLevel, 1);
  assert.equal(outcome.newLevel, 2);
  assert.equal(outcome.state.progression.level, 2);
  assert.equal(outcome.state.mood.mood, 'excited', 'a level-up is celebrated, not just happy');
  assert.equal(outcome.state.bond.points, BOND.workGain + BOND.levelUpGain);
});

test('care lifts the mood to love and grows the bond by the care gain', () => {
  const outcome = applyCoreEvent(createCoreState(), { type: 'care' });
  assert.equal(outcome.state.mood.mood, 'love');
  assert.equal(outcome.state.bond.points, BOND.careGain);
  assert.equal(outcome.xpGained, 0);
  assert.equal(outcome.leveledUp, false);
});

test('neglect sinks the mood to sad; rest makes it tired', () => {
  assert.equal(applyCoreEvent(createCoreState(), { type: 'neglect' }).state.mood.mood, 'sad');
  assert.equal(applyCoreEvent(createCoreState(), { type: 'rest' }).state.mood.mood, 'tired');
});

test('tick advances the mood decay without touching XP or bond', () => {
  const celebrated = applyCoreEvent(createCoreState(), { type: 'completedWork', xp: 100 }).state;
  const before = celebrated;
  const outcome = applyCoreEvent(celebrated, { type: 'tick', dt: 100 });
  assert.equal(outcome.state.mood.mood, 'neutral', 'excited decayed through happy to neutral');
  assert.deepEqual(outcome.state.progression, before.progression);
  assert.deepEqual(outcome.state.bond, before.bond);
});

test('completedWork with an invalid XP amount throws and changes nothing', () => {
  const state = createCoreState();
  for (const bad of [-1, NaN, Infinity]) {
    assert.throws(() => applyCoreEvent(state, { type: 'completedWork', xp: bad }), RangeError);
  }
  assert.deepEqual(state, createCoreState());
});

test('applyCoreEvent never mutates the input state', () => {
  const state = createCoreState();
  applyCoreEvent(state, { type: 'completedWork', xp: 500 });
  assert.deepEqual(state, createCoreState());
});

test('the core survives a long run of work without breaking invariants', () => {
  let state = createCoreState();
  const events: CoreEvent[] = [];
  for (let i = 0; i < 50; i++) events.push({ type: 'completedWork', xp: 37 });
  for (const event of events) state = applyCoreEvent(state, event).state;
  assert.equal(state.progression.xp, 50 * 37);
  assert.ok(state.progression.level > 1);
  assert.ok(state.bond.points > 0 && state.bond.points <= BOND.max);
  assert.ok(state.progression.level <= XP.maxLevel);
});