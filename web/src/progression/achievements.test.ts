// Unit tests for the achievements/badges layer (D1, S1).
// Achievements are DERIVED from the core: a predicate table evaluated
// against ProgressionCoreState + counters, fed by the honest CoreOutcome —
// core.ts is never extended. The unlocked set is new persisted state
// (./meta.ts); this module only decides what is newly true.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { ACHIEVEMENTS, BOND } from './constants.ts';
import { applyCoreEvent, createCoreState, type CoreOutcome } from './core.ts';
import {
  ACHIEVEMENT_TABLE,
  achievementById,
  countersFromOutcome,
  createAchievementCounters,
  newlyUnlockedAchievements,
} from './achievements.ts';

/** A work outcome with the given XP, from the real core (never faked). */
function workOutcome(xp: number): CoreOutcome {
  return applyCoreEvent(createCoreState(), { type: 'completedWork', xp });
}

test('the achievement table has unique ids and complete entries', () => {
  const ids = new Set<string>();
  for (const achievement of ACHIEVEMENT_TABLE) {
    assert.equal(typeof achievement.id, 'string');
    assert.ok(achievement.id.length > 0);
    assert.equal(ids.has(achievement.id), false, `duplicate id ${achievement.id}`);
    ids.add(achievement.id);
    assert.ok(achievement.name.length > 0);
    assert.ok(achievement.description.length > 0);
    assert.equal(typeof achievement.test, 'function');
  }
  assert.ok(ACHIEVEMENT_TABLE.length >= 5, 'the table is not a stub');
});

test('createAchievementCounters is the fresh counters: all zero', () => {
  assert.deepEqual(createAchievementCounters(), {
    runs: 0,
    pets: 0,
    levelUps: 0,
    questsCompleted: 0,
    bestStreak: 0,
  });
});

test('countersFromOutcome counts a work run and its levels gained', () => {
  const outcome = workOutcome(250); // level 1 -> 3
  assert.equal(outcome.leveledUp, true);
  const counters = countersFromOutcome(createAchievementCounters(), outcome, 'work');
  assert.equal(counters.runs, 1);
  assert.equal(counters.levelUps, outcome.newLevel - outcome.previousLevel);
  assert.equal(counters.pets, 0);
});

test('countersFromOutcome counts a care event', () => {
  const outcome = applyCoreEvent(createCoreState(), { type: 'care' });
  const counters = countersFromOutcome(createAchievementCounters(), outcome, 'care');
  assert.equal(counters.pets, 1);
  assert.equal(counters.runs, 0);
  assert.equal(counters.levelUps, 0);
});

test('countersFromOutcome is pure: the input counters are never mutated', () => {
  const counters = createAchievementCounters();
  const snapshot = { ...counters };
  countersFromOutcome(counters, workOutcome(25), 'work');
  assert.deepEqual(counters, snapshot);
});

test('a fresh state with zero counters unlocks nothing', () => {
  const unlocked = newlyUnlockedAchievements(
    createCoreState(),
    createAchievementCounters(),
    [],
  );
  assert.deepEqual(unlocked, []);
});

test('the first completed run unlocks first-steps (derived from the counters)', () => {
  const outcome = workOutcome(25);
  const counters = countersFromOutcome(createAchievementCounters(), outcome, 'work');
  const unlocked = newlyUnlockedAchievements(outcome.state, counters, []);
  const ids = unlocked.map((a) => a.id);
  assert.ok(ids.includes('first-steps'));
});

test('a level-up unlocks first-level-up and rising at level 5', () => {
  // Cumulative XP to level 5 under the real curve: 100 + 120 + 140 + 160 = 520.
  const outcome = workOutcome(520);
  assert.ok(outcome.newLevel >= 5);
  const counters = countersFromOutcome(createAchievementCounters(), outcome, 'work');
  const ids = newlyUnlockedAchievements(outcome.state, counters, []).map((a) => a.id);
  assert.ok(ids.includes('first-level-up'));
  assert.ok(ids.includes('rising'));
  assert.ok(ids.includes('century')); // 520 XP >= 100
});

test('care lifts the mood to love and unlocks smitten', () => {
  const outcome = applyCoreEvent(createCoreState(), { type: 'care' });
  assert.equal(outcome.state.mood.mood, 'love');
  const counters = countersFromOutcome(createAchievementCounters(), outcome, 'care');
  const ids = newlyUnlockedAchievements(outcome.state, counters, []).map((a) => a.id);
  assert.ok(ids.includes('smitten'));
});

test('the top bond tier unlocks best-friend', () => {
  let state = createCoreState();
  // Bond grows 5 per work run + 50 per level-up; drive it to the top tier.
  for (let i = 0; i < 60; i++) {
    state = applyCoreEvent(state, { type: 'completedWork', xp: 25 }).state;
  }
  assert.ok(state.bond.points >= BOND.tiers[BOND.tiers.length - 1]);
  const counters = createAchievementCounters();
  const ids = newlyUnlockedAchievements(state, counters, []).map((a) => a.id);
  assert.ok(ids.includes('best-friend'));
});

test('counters drive the streak, quest and care badges', () => {
  const counters = {
    ...createAchievementCounters(),
    bestStreak: ACHIEVEMENTS.streakDays,
    questsCompleted: ACHIEVEMENTS.taskmasterQuests,
    pets: ACHIEVEMENTS.caringPets,
  };
  const ids = newlyUnlockedAchievements(createCoreState(), counters, []).map((a) => a.id);
  assert.ok(ids.includes('on-a-roll'));
  assert.ok(ids.includes('taskmaster'));
  assert.ok(ids.includes('busy-hands'));
});

test('already-unlocked achievements are never reported again', () => {
  const outcome = workOutcome(25);
  const counters = countersFromOutcome(createAchievementCounters(), outcome, 'work');
  const first = newlyUnlockedAchievements(outcome.state, counters, []);
  assert.ok(first.length > 0);
  const unlockedIds = first.map((a) => a.id);
  const second = newlyUnlockedAchievements(outcome.state, counters, unlockedIds);
  assert.deepEqual(second, []);
});

test('achievementById finds known ids and returns null for unknown ones', () => {
  assert.equal(achievementById('first-steps')?.id, 'first-steps');
  assert.equal(achievementById('no-such-badge'), null);
});