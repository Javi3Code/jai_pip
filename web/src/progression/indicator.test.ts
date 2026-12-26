// Unit tests for the XP/level indicator view (C1 presentation): the honest
// display derivation from the core's level progress, and the rack gadget
// factory. Never a fabricated number.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  createProgressionState,
  levelFromXp,
  levelProgress,
  type LevelProgress,
} from './progression.ts';
import {
  PROGRESSION_GADGET_ID,
  createProgressionGadget,
  indicatorView,
} from './indicator.ts';

function progressFor(xp: number): LevelProgress {
  return levelProgress({ xp, level: levelFromXp(xp) });
}

test('a fresh progression shows level 1 and the real XP-to-next', () => {
  const view = indicatorView(levelProgress(createProgressionState()));
  assert.equal(view.levelLabel, 'LV 1');
  assert.equal(view.xpLabel, '0 / 100 XP');
  assert.equal(view.ratio, 0);
  assert.equal(view.atMaxLevel, false);
});

test('mid-level progress shows the real accrued XP and the fill ratio', () => {
  // Level 2 starts at 100 XP and needs 120 more; 40 XP in -> 40/120.
  const view = indicatorView(progressFor(140));
  assert.equal(view.levelLabel, 'LV 2');
  assert.equal(view.xpLabel, '40 / 120 XP');
  assert.ok(Math.abs(view.ratio - 40 / 120) < 1e-9);
  assert.equal(view.atMaxLevel, false);
});

test('the max level is honest: MAX, no XP bar, ratio 1', () => {
  const view = indicatorView(levelProgress({ xp: 100000, level: 50 }));
  assert.equal(view.levelLabel, 'MAX');
  assert.equal(view.atMaxLevel, true);
  assert.equal(view.ratio, 1);
  assert.match(view.xpLabel, /max/i, 'the XP label says the level is maxed');
});

test('the accessible label carries the honest numbers', () => {
  const view = indicatorView(progressFor(140));
  assert.match(view.ariaLabel, /level 2/i);
  assert.match(view.ariaLabel, /40/);
  assert.match(view.ariaLabel, /120/);
});

test('the ratio is always within [0, 1]', () => {
  for (const xp of [0, 1, 99, 100, 101, 219, 220, 5000, 1000000]) {
    const view = indicatorView(progressFor(xp));
    assert.ok(view.ratio >= 0 && view.ratio <= 1, `ratio out of range for xp=${xp}`);
  }
});

test('the gadget mounts on the progression slot and toggles the details', async () => {
  const toggled: number[] = [];
  const failures: string[] = [];
  const gadget = createProgressionGadget({
    toggleDetails: () => toggled.push(1),
    reportFailure: (error) => failures.push(error),
  });
  assert.equal(gadget.id, PROGRESSION_GADGET_ID);
  await gadget.onPress();
  assert.deepEqual(toggled, [1]);
  assert.deepEqual(failures, []);
});

test('the gadget press reports a throwing toggler honestly', async () => {
  const failures: string[] = [];
  const gadget = createProgressionGadget({
    toggleDetails: () => {
      throw new Error('popover exploded');
    },
    reportFailure: (error) => failures.push(error),
  });
  await gadget.onPress();
  assert.equal(failures.length, 1);
  assert.match(failures[0], /progression gadget/);
  assert.match(failures[0], /popover exploded/);
});