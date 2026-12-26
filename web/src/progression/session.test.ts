// Unit tests for the progression session orchestrator: honest load, event
// application through the untouched core, and the persist policy (save on
// meaningful change, throttled moodTime drift). Uses a fake storage only.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { SAVE_KEY, SAVE_VERSION } from './constants.ts';
import { createProgressionSession, WORK_XP_PER_RUN } from './session.ts';
import type { ProgressStorage } from './save.ts';

function createFakeStorage(initial: Record<string, string> = {}): ProgressStorage & {
  dump(): Record<string, string>;
} {
  const map = new Map(Object.entries(initial));
  return {
    getItem: (key) => map.get(key) ?? null,
    setItem: (key, value) => void map.set(key, value),
    removeItem: (key) => void map.delete(key),
    dump: () => Object.fromEntries(map),
  };
}

function savedPayload(storage: ProgressStorage): Record<string, unknown> | null {
  const raw = storage.getItem(SAVE_KEY);
  return raw === null ? null : (JSON.parse(raw) as Record<string, unknown>);
}

test('an empty storage loads a fresh state honestly (reason: missing)', () => {
  const storage = createFakeStorage();
  const session = createProgressionSession({ storage });
  assert.equal(session.load.status, 'fresh');
  if (session.load.status !== 'fresh') return;
  assert.equal(session.load.reason, 'missing');
  assert.deepEqual(session.getState().progression, { xp: 0, level: 1 });
  assert.equal(session.getState().mood.mood, 'neutral');
  assert.equal(session.getState().bond.points, 0);
});

test('a valid save is restored with its real numbers', () => {
  const storage = createFakeStorage({
    [SAVE_KEY]: JSON.stringify({
      version: SAVE_VERSION,
      xp: 250,
      level: 3,
      mood: 'happy',
      moodTime: 12,
      bond: 60,
      savedAt: 1,
    }),
  });
  const session = createProgressionSession({ storage });
  assert.equal(session.load.status, 'restored');
  const state = session.getState();
  assert.equal(state.progression.xp, 250);
  assert.equal(state.progression.level, 3);
  assert.equal(state.mood.mood, 'happy');
  assert.equal(state.mood.moodTime, 12);
  assert.equal(state.bond.points, 60);
});

test('a corrupt save falls back to fresh state honestly (reason: corrupt)', () => {
  const storage = createFakeStorage({ [SAVE_KEY]: '{not json' });
  const session = createProgressionSession({ storage });
  assert.equal(session.load.status, 'fresh');
  if (session.load.status !== 'fresh') return;
  assert.equal(session.load.reason, 'corrupt');
  assert.deepEqual(session.getState().progression, { xp: 0, level: 1 });
});

test('a version-mismatched save falls back honestly (reason: unsupported-version)', () => {
  const storage = createFakeStorage({
    [SAVE_KEY]: JSON.stringify({ version: 999, xp: 0, level: 1, mood: 'neutral', moodTime: 0, bond: 0, savedAt: 1 }),
  });
  const session = createProgressionSession({ storage });
  assert.equal(session.load.status, 'fresh');
  if (session.load.status !== 'fresh') return;
  assert.equal(session.load.reason, 'unsupported-version');
});

test('completedWork applies the core event and persists the new XP', () => {
  const storage = createFakeStorage();
  const session = createProgressionSession({ storage });
  const outcome = session.apply({ type: 'completedWork', xp: WORK_XP_PER_RUN });
  assert.equal(outcome.xpGained, WORK_XP_PER_RUN);
  assert.equal(outcome.leveledUp, false);
  assert.equal(session.getState().progression.xp, WORK_XP_PER_RUN);
  const payload = savedPayload(storage);
  assert.ok(payload, 'the change was persisted');
  assert.equal(payload?.xp, WORK_XP_PER_RUN);
  assert.equal(payload?.level, 1);
});

test('a level-up persists immediately and reports the honest outcome', () => {
  const storage = createFakeStorage();
  const session = createProgressionSession({ storage });
  // Level 2 needs 100 XP; award it in two runs.
  session.apply({ type: 'completedWork', xp: 60 });
  const outcome = session.apply({ type: 'completedWork', xp: 60 });
  assert.equal(outcome.leveledUp, true);
  assert.equal(outcome.previousLevel, 1);
  assert.equal(outcome.newLevel, 2);
  assert.equal(outcome.state.mood.mood, 'excited');
  const payload = savedPayload(storage);
  assert.equal(payload?.level, 2);
  assert.equal(payload?.xp, 120);
});

test('an invalid XP amount throws and persists nothing', () => {
  const storage = createFakeStorage();
  const session = createProgressionSession({ storage });
  assert.throws(() => session.apply({ type: 'completedWork', xp: -5 }), RangeError);
  assert.throws(() => session.apply({ type: 'completedWork', xp: Number.NaN }), RangeError);
  assert.equal(savedPayload(storage), null, 'a rejected event never writes a save');
  assert.deepEqual(session.getState().progression, { xp: 0, level: 1 });
});

test('a mood change (care) persists immediately', () => {
  const storage = createFakeStorage();
  const session = createProgressionSession({ storage });
  session.apply({ type: 'care' });
  const payload = savedPayload(storage);
  assert.equal(payload?.mood, 'love');
  assert.equal(payload?.bond, 10);
});

test('ticks do not persist until the moodTime drift crosses the threshold', () => {
  const storage = createFakeStorage();
  const session = createProgressionSession({ storage });
  session.apply({ type: 'care' }); // persists mood=love, moodTime=0
  const before = savedPayload(storage);
  // Small drift: no write (the payload reference must not change).
  session.apply({ type: 'tick', dt: 5 });
  session.apply({ type: 'tick', dt: 5 });
  assert.deepEqual(savedPayload(storage), before, 'small moodTime drift is not persisted');
  // Drift past the threshold: the save is refreshed.
  session.apply({ type: 'tick', dt: 60 });
  const after = savedPayload(storage);
  assert.ok(after);
  assert.ok((after?.moodTime as number) >= 30, 'the drift is persisted once it crosses the threshold');
});

test('flush persists the current state on demand', () => {
  const storage = createFakeStorage();
  const session = createProgressionSession({ storage });
  session.apply({ type: 'completedWork', xp: 40 });
  // The change already persisted; flush must be idempotent and safe.
  session.flush();
  assert.equal(savedPayload(storage)?.xp, 40);
});

test('the session never mutates the loaded state object', () => {
  const storage = createFakeStorage();
  const session = createProgressionSession({ storage });
  const before = session.getState();
  session.apply({ type: 'completedWork', xp: 10 });
  assert.equal(before.progression.xp, 0, 'the previous state object is untouched');
});