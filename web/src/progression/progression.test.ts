// Unit tests for the pure XP/levels progression model (C1 logic, S8).
// Deterministic: XP accrues from completed work, levels follow the XP curve
// in ./constants.ts. No DOM, no three.js, no storage.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  awardXp,
  createProgressionState,
  cumulativeXpForLevel,
  levelFromXp,
  levelProgress,
} from './progression.ts';
import { XP } from './constants.ts';

test('a fresh progression starts at level 1 with zero XP', () => {
  const state = createProgressionState();
  assert.equal(state.xp, 0);
  assert.equal(state.level, 1);
});

test('the XP curve: each level needs baseStep + growthPerLevel*(level-1) more XP', () => {
  // Level 1 -> 2 costs XP.baseStep; every further level costs growthPerLevel more.
  assert.equal(XP.baseStep, 100);
  assert.equal(XP.growthPerLevel, 20);
  assert.equal(100 + 20 * 0, 100);
  assert.equal(100 + 20 * 1, 120);
  assert.equal(100 + 20 * 2, 140);
});

test('cumulativeXpForLevel sums the curve from level 1', () => {
  assert.equal(cumulativeXpForLevel(1), 0);
  assert.equal(cumulativeXpForLevel(2), 100); // 100
  assert.equal(cumulativeXpForLevel(3), 220); // 100 + 120
  assert.equal(cumulativeXpForLevel(4), 360); // 100 + 120 + 140
  assert.equal(cumulativeXpForLevel(5), 520); // + 160
});

test('levelFromXp maps XP to the level whose threshold it has reached', () => {
  assert.equal(levelFromXp(0), 1);
  assert.equal(levelFromXp(99), 1);
  assert.equal(levelFromXp(100), 2);
  assert.equal(levelFromXp(219), 2);
  assert.equal(levelFromXp(220), 3);
  assert.equal(levelFromXp(520), 5);
});

test('levelFromXp caps at the max level', () => {
  assert.equal(levelFromXp(Number.MAX_SAFE_INTEGER), XP.maxLevel);
});

test('awardXp accrues XP without leveling up below the threshold', () => {
  const result = awardXp(createProgressionState(), 60);
  assert.equal(result.state.xp, 60);
  assert.equal(result.state.level, 1);
  assert.equal(result.leveledUp, false);
  assert.equal(result.xpGained, 60);
  assert.equal(result.previousLevel, 1);
  assert.equal(result.newLevel, 1);
});

test('awardXp detects a level-up exactly at the threshold', () => {
  const result = awardXp(createProgressionState(), 100);
  assert.equal(result.state.xp, 100);
  assert.equal(result.state.level, 2);
  assert.equal(result.leveledUp, true);
  assert.equal(result.previousLevel, 1);
  assert.equal(result.newLevel, 2);
  assert.equal(result.levelsGained, 1);
});

test('awardXp can gain several levels at once from one award', () => {
  // 250 XP crosses level 2 (100) and level 3 (220) but not level 4 (380).
  const result = awardXp(createProgressionState(), 250);
  assert.equal(result.state.level, 3);
  assert.equal(result.leveledUp, true);
  assert.equal(result.levelsGained, 2);
  assert.equal(result.newLevel, 3);
});

test('awardXp keeps accruing XP at the max level without raising it', () => {
  const maxed = { xp: cumulativeXpForLevel(XP.maxLevel), level: XP.maxLevel };
  const result = awardXp(maxed, 50);
  assert.equal(result.state.xp, maxed.xp + 50);
  assert.equal(result.state.level, XP.maxLevel);
  assert.equal(result.leveledUp, false);
});

test('awardXp rejects invalid amounts honestly (throws, state untouched)', () => {
  const state = createProgressionState();
  for (const bad of [-1, -0.5, NaN, Infinity, -Infinity]) {
    assert.throws(() => awardXp(state, bad), RangeError, `amount ${bad} must be rejected`);
  }
  assert.deepEqual(state, { xp: 0, level: 1 }, 'the input state is never mutated');
});

test('levelProgress reports XP into the current level and the ratio to the next', () => {
  const state = { xp: 160, level: 2 }; // 60 XP into level 2, which needs 120
  const progress = levelProgress(state);
  assert.equal(progress.level, 2);
  assert.equal(progress.xpIntoLevel, 60);
  assert.equal(progress.xpNeeded, 120);
  assert.equal(progress.ratio, 0.5);
  assert.equal(progress.atMaxLevel, false);
});

test('levelProgress at the max level reports atMaxLevel with ratio 1', () => {
  const maxed = { xp: cumulativeXpForLevel(XP.maxLevel), level: XP.maxLevel };
  const progress = levelProgress(maxed);
  assert.equal(progress.atMaxLevel, true);
  assert.equal(progress.ratio, 1);
});

test('awardXp never mutates the input state', () => {
  const state = createProgressionState();
  awardXp(state, 100);
  assert.deepEqual(state, { xp: 0, level: 1 });
});