// Unit tests for the daily loop / streaks / quests (D2, S1).
// The day key is INJECTED (like `savedAt` in save.ts) — the module never
// reads a clock, so every test drives explicit days. Honesty invariant:
// a stale streak resets to zero honestly, quest progress is per-day, and
// an invalid day key throws instead of being silently accepted.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { DAILY } from './constants.ts';
import {
  checkDay,
  createDailyState,
  dayKeyFromDate,
  isDayKey,
  previousDayKey,
  questProgress,
  recordActivity,
} from './daily.ts';

test('dayKeyFromDate formats a local date as YYYY-MM-DD with zero padding', () => {
  assert.equal(dayKeyFromDate(new Date(2026, 0, 5, 12)), '2026-01-05');
  assert.equal(dayKeyFromDate(new Date(2026, 11, 31, 23, 59)), '2026-12-31');
  assert.equal(dayKeyFromDate(new Date(2026, 8, 9)), '2026-09-09');
});

test('previousDayKey walks back one day across month and year boundaries', () => {
  assert.equal(previousDayKey('2026-01-05'), '2026-01-04');
  assert.equal(previousDayKey('2026-03-01'), '2026-02-28'); // non-leap year
  assert.equal(previousDayKey('2024-03-01'), '2024-02-29'); // leap year
  assert.equal(previousDayKey('2026-01-01'), '2025-12-31');
});

test('previousDayKey rejects malformed or impossible day keys (null, never fabricated)', () => {
  assert.equal(previousDayKey('not-a-day'), null);
  assert.equal(previousDayKey('2026-1-5'), null); // not zero-padded
  assert.equal(previousDayKey('2026-13-01'), null); // month out of range
  assert.equal(previousDayKey('2026-02-30'), null); // impossible date
  assert.equal(previousDayKey(''), null);
});

test('isDayKey accepts only well-formed YYYY-MM-DD keys', () => {
  assert.equal(isDayKey('2026-01-05'), true);
  assert.equal(isDayKey('2026-02-29'), false); // 2026 is not a leap year
  assert.equal(isDayKey('2026-1-5'), false);
  assert.equal(isDayKey('20260105'), false);
  assert.equal(isDayKey(''), false);
  assert.equal(isDayKey(null), false);
  assert.equal(isDayKey(42), false);
});

test('createDailyState is the fresh daily state: no activity, zero streaks', () => {
  assert.deepEqual(createDailyState(), {
    lastActiveDay: null,
    streak: 0,
    bestStreak: 0,
    quests: { day: null, runs: 0, pets: 0 },
  });
});

test('the first activity of a day starts a streak of one and rolls the quests', () => {
  const award = recordActivity(createDailyState(), '2026-01-05', 'run');
  assert.equal(award.dayRolled, true);
  assert.equal(award.streak, 1);
  assert.equal(award.state.lastActiveDay, '2026-01-05');
  assert.equal(award.state.streak, 1);
  assert.deepEqual(award.state.quests, { day: '2026-01-05', runs: 1, pets: 0 });
});

test('same-day activity keeps the streak and accumulates quest progress', () => {
  let state = createDailyState();
  state = recordActivity(state, '2026-01-05', 'run').state;
  const award = recordActivity(state, '2026-01-05', 'run');
  assert.equal(award.dayRolled, false);
  assert.equal(award.streak, 1);
  assert.equal(award.state.quests.runs, 2);
});

test('consecutive days extend the streak; a gap resets it to one', () => {
  let state = recordActivity(createDailyState(), '2026-01-05', 'run').state;
  state = recordActivity(state, '2026-01-06', 'run').state; // consecutive
  assert.equal(state.streak, 2);
  state = recordActivity(state, '2026-01-08', 'run').state; // gap (01-07 missed)
  assert.equal(state.streak, 1);
  assert.equal(state.bestStreak, 2, 'the best streak survives the break');
});

test('bestStreak tracks the highest streak ever', () => {
  let state = createDailyState();
  for (const day of ['2026-01-01', '2026-01-02', '2026-01-03']) {
    state = recordActivity(state, day, 'run').state;
  }
  assert.equal(state.streak, 3);
  assert.equal(state.bestStreak, 3);
  state = recordActivity(state, '2026-01-09', 'run').state; // break
  assert.equal(state.streak, 1);
  assert.equal(state.bestStreak, 3);
});

test('the run quest completes exactly when its target is reached, once', () => {
  let state = createDailyState();
  const target = DAILY.questRunTarget;
  let completed = 0;
  for (let i = 1; i <= target + 1; i++) {
    const award = recordActivity(state, '2026-01-05', 'run');
    completed += award.questsCompletedNow;
    state = award.state;
    if (i === target) {
      assert.equal(award.questsCompletedNow, 1, 'the run quest completes at the target');
      assert.equal(award.quests.runQuestComplete, true);
    }
    if (i === target + 1) {
      assert.equal(award.questsCompletedNow, 0, 'the quest never re-completes');
    }
  }
  assert.equal(completed, 1);
});

test('the care quest completes exactly when its target is reached', () => {
  let state = createDailyState();
  for (let i = 1; i < DAILY.questPetTarget; i++) {
    const award = recordActivity(state, '2026-01-05', 'pet');
    assert.equal(award.questsCompletedNow, 0);
    state = award.state;
  }
  const award = recordActivity(state, '2026-01-05', 'pet');
  assert.equal(award.questsCompletedNow, 1);
  assert.equal(award.quests.careQuestComplete, true);
  assert.equal(award.quests.allComplete, false, 'the run quest is still open');
});

test('both quests complete on the same day reports allComplete', () => {
  let state = createDailyState();
  for (let i = 0; i < DAILY.questRunTarget; i++) {
    state = recordActivity(state, '2026-01-05', 'run').state;
  }
  for (let i = 0; i < DAILY.questPetTarget; i++) {
    state = recordActivity(state, '2026-01-05', 'pet').state;
  }
  const view = questProgress(state, '2026-01-05');
  assert.equal(view.runQuestComplete, true);
  assert.equal(view.careQuestComplete, true);
  assert.equal(view.allComplete, true);
});

test('a new day resets the quest progress honestly', () => {
  let state = createDailyState();
  state = recordActivity(state, '2026-01-05', 'run').state;
  state = recordActivity(state, '2026-01-05', 'pet').state;
  const award = recordActivity(state, '2026-01-06', 'run');
  assert.equal(award.dayRolled, true);
  assert.deepEqual(award.state.quests, { day: '2026-01-06', runs: 1, pets: 0 });
});

test('questProgress reads zeros for a day with no recorded progress', () => {
  const state = recordActivity(createDailyState(), '2026-01-05', 'run').state;
  const view = questProgress(state, '2026-01-06'); // no progress on 01-06
  assert.equal(view.runs, 0);
  assert.equal(view.pets, 0);
  assert.equal(view.runQuestComplete, false);
  assert.equal(view.careQuestComplete, false);
  assert.equal(view.allComplete, false);
  assert.equal(view.runTarget, DAILY.questRunTarget);
  assert.equal(view.petTarget, DAILY.questPetTarget);
});

test('recordActivity throws on an invalid day key and never mutates the state', () => {
  const state = createDailyState();
  const snapshot = JSON.parse(JSON.stringify(state));
  assert.throws(() => recordActivity(state, '2026-1-5', 'run'), RangeError);
  assert.throws(() => recordActivity(state, 'nonsense', 'pet'), RangeError);
  assert.deepEqual(state, snapshot, 'the rejected call changes nothing');
});

test('recordActivity is pure: the input state is never mutated', () => {
  const state = createDailyState();
  const snapshot = JSON.parse(JSON.stringify(state));
  recordActivity(state, '2026-01-05', 'run');
  assert.deepEqual(state, snapshot);
});

test('checkDay resets a stale streak to zero honestly', () => {
  let state = recordActivity(createDailyState(), '2026-01-05', 'run').state;
  state = recordActivity(state, '2026-01-06', 'run').state; // streak 2
  const checked = checkDay(state, '2026-01-09'); // two days stale
  assert.equal(checked.streak, 0);
  assert.equal(checked.bestStreak, 2, 'the best streak is history, kept');
  assert.equal(checked.lastActiveDay, '2026-01-06', 'the last active day is kept');
});

test('checkDay keeps a streak that is still active (today or yesterday)', () => {
  const state = recordActivity(createDailyState(), '2026-01-05', 'run').state;
  assert.equal(checkDay(state, '2026-01-05').streak, 1); // today
  assert.equal(checkDay(state, '2026-01-06').streak, 1); // yesterday
});

test('checkDay leaves a never-active state untouched', () => {
  const state = createDailyState();
  assert.deepEqual(checkDay(state, '2026-01-05'), state);
});