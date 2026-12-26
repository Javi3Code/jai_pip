// Unit tests for the pure bonding/affinity model (C6, S1).
// Bond grows with interaction and care, clamped at the max; tiers are derived
// from the thresholds in ./constants.ts. No DOM, no side effects.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { applyBondEvent, bondProgress, createBondState } from './bond.ts';
import { BOND } from './constants.ts';

test('a fresh bond starts at zero', () => {
  assert.equal(createBondState().points, 0);
});

test('care, work and level-up events each grow the bond by their gain', () => {
  assert.equal(applyBondEvent(createBondState(), 'care').points, BOND.careGain);
  assert.equal(applyBondEvent(createBondState(), 'work').points, BOND.workGain);
  assert.equal(applyBondEvent(createBondState(), 'levelUp').points, BOND.levelUpGain);
});

test('bond growth accumulates across events', () => {
  let bond = createBondState();
  bond = applyBondEvent(bond, 'care');
  bond = applyBondEvent(bond, 'work');
  bond = applyBondEvent(bond, 'levelUp');
  assert.equal(bond.points, BOND.careGain + BOND.workGain + BOND.levelUpGain);
});

test('bond is clamped at the max and never exceeds it', () => {
  let bond = createBondState();
  for (let i = 0; i < 10_000; i++) bond = applyBondEvent(bond, 'care');
  assert.equal(bond.points, BOND.max);
});

test('bond tiers follow the thresholds, boundary inclusive', () => {
  const tierAt = (points: number) => bondProgress({ points }).tier;
  assert.equal(tierAt(0), 0);
  assert.equal(tierAt(BOND.tiers[1] - 1), 0);
  assert.equal(tierAt(BOND.tiers[1]), 1);
  assert.equal(tierAt(BOND.tiers[BOND.tiers.length - 1]), BOND.tiers.length - 1);
  assert.equal(tierAt(BOND.max), BOND.tiers.length - 1);
});

test('bondProgress reports points, ratio, tier name and distance to the next tier', () => {
  const progress = bondProgress({ points: BOND.tiers[1] / 2 });
  assert.equal(progress.points, BOND.tiers[1] / 2);
  assert.equal(progress.max, BOND.max);
  assert.equal(progress.ratio, progress.points / BOND.max);
  assert.equal(progress.tierName, BOND.tierNames[progress.tier]);
  assert.equal(progress.toNextTier, BOND.tiers[progress.tier + 1] - progress.points);

  const maxed = bondProgress({ points: BOND.max });
  assert.equal(maxed.toNextTier, null, 'no next tier at the top');
});

test('bond events never mutate the input state', () => {
  const bond = createBondState();
  applyBondEvent(bond, 'care');
  assert.equal(bond.points, 0);
});