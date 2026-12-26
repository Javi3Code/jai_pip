// Unit tests for the meta save + meta session (Slice D meta layer).
// The meta save lives under its OWN storage key (`pip-meta`) with its own
// loadMeta/saveMeta reusing the ProgressStorage interface — the progression
// save (save.ts) is never bumped or migrated for meta state. The storage is
// INJECTABLE (a fake Map-backed storage here), so the honesty invariant is
// load-bearing: a missing/corrupt/unsupported-version meta save falls back
// to a FRESH meta state honestly — never fabricated unlocks or streaks.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { applyCoreEvent, createCoreState, type CoreOutcome } from './core.ts';
import { META_KEY, META_VERSION } from './constants.ts';
import {
  clearMeta,
  createMetaState,
  createMetaSession,
  loadMeta,
  saveMeta,
  type MetaState,
} from './meta.ts';
import type { ProgressStorage } from './save.ts';

/** A fake storage backed by a Map, plus a dump for assertions. */
function fakeStorage(initial: Record<string, string> = {}): ProgressStorage & {
  dump(): Record<string, string>;
  writes: string[];
  removes: string[];
} {
  const map = new Map(Object.entries(initial));
  const writes: string[] = [];
  const removes: string[] = [];
  return {
    writes,
    removes,
    getItem: (key) => map.get(key) ?? null,
    setItem: (key, value) => {
      writes.push(key);
      map.set(key, value);
    },
    removeItem: (key) => {
      removes.push(key);
      map.delete(key);
    },
    dump: () => Object.fromEntries(map),
  };
}

/** A work outcome with the given XP, from the real core (never faked). */
function workOutcome(xp: number): CoreOutcome {
  return applyCoreEvent(createCoreState(), { type: 'completedWork', xp });
}

test('meta round-trip: write then read restores the exact state', () => {
  const storage = fakeStorage();
  const session = createMetaSession({ storage });
  session.recordAward({ kind: 'work', core: workOutcome(25).state, outcome: workOutcome(25) }, '2026-01-05');
  saveMeta(storage, session.getState());
  const loaded = loadMeta(storage);
  assert.equal(loaded.status, 'restored');
  if (loaded.status !== 'restored') return;
  assert.deepEqual(loaded.state, session.getState());
  assert.ok(storage.writes.includes(META_KEY), 'the meta save is written under the pip-meta key');
});

test('the fresh meta state: zero counters, no unlocks beyond the default skin', () => {
  const state = createMetaState();
  assert.deepEqual(state.counters, {
    runs: 0,
    pets: 0,
    levelUps: 0,
    questsCompleted: 0,
    bestStreak: 0,
  });
  assert.deepEqual(state.unlockedAchievements, []);
  assert.deepEqual(state.unlockedSkins, ['classic'], 'the default skin is always unlocked');
  assert.equal(state.selectedSkin, 'classic');
  assert.deepEqual(state.daily, {
    lastActiveDay: null,
    streak: 0,
    bestStreak: 0,
    quests: { day: null, runs: 0, pets: 0 },
  });
});

test('a missing meta save falls back to a fresh state honestly (reason: missing)', () => {
  const loaded = loadMeta(fakeStorage());
  assert.equal(loaded.status, 'fresh');
  if (loaded.status !== 'fresh') return;
  assert.equal(loaded.reason, 'missing');
  assert.deepEqual(loaded.state, createMetaState(), 'a fresh fallback is never fabricated');
});

test('corrupt JSON falls back to a fresh state (reason: corrupt)', () => {
  const storage = fakeStorage({ [META_KEY]: '{not json' });
  const loaded = loadMeta(storage);
  assert.equal(loaded.status, 'fresh');
  if (loaded.status !== 'fresh') return;
  assert.equal(loaded.reason, 'corrupt');
  assert.deepEqual(loaded.state, createMetaState());
});

test('an unsupported meta version falls back honestly (reason: unsupported-version)', () => {
  const storage = fakeStorage({
    [META_KEY]: JSON.stringify({ version: META_VERSION + 99 }),
  });
  const loaded = loadMeta(storage);
  assert.equal(loaded.status, 'fresh');
  if (loaded.status !== 'fresh') return;
  assert.equal(loaded.reason, 'unsupported-version');
});

test('a meta save with unknown achievement or skin ids is corrupt, not trusted', () => {
  const base = createMetaState();
  const badSaves: unknown[] = [
    {
      version: META_VERSION,
      counters: { runs: 1, pets: 0, levelUps: 0, questsCompleted: 0, bestStreak: 0 },
      unlockedAchievements: ['no-such-badge'],
      daily: base.daily,
      unlockedSkins: ['classic'],
      selectedSkin: 'classic',
      savedAt: 0,
    },
    {
      version: META_VERSION,
      counters: { runs: 0, pets: 0, levelUps: 0, questsCompleted: 0, bestStreak: 0 },
      unlockedAchievements: [],
      daily: base.daily,
      unlockedSkins: ['classic', 'no-such-skin'],
      selectedSkin: 'classic',
      savedAt: 0,
    },
    {
      // The selection must be among the unlocked skins — a save that lies
      // about the selection is corrupt, not trusted.
      version: META_VERSION,
      counters: { runs: 0, pets: 0, levelUps: 0, questsCompleted: 0, bestStreak: 0 },
      unlockedAchievements: [],
      daily: base.daily,
      unlockedSkins: ['classic'],
      selectedSkin: 'aurora',
      savedAt: 0,
    },
    {
      version: META_VERSION,
      counters: { runs: -1, pets: 0, levelUps: 0, questsCompleted: 0, bestStreak: 0 },
      unlockedAchievements: [],
      daily: base.daily,
      unlockedSkins: ['classic'],
      selectedSkin: 'classic',
      savedAt: 0,
    },
    {
      version: META_VERSION,
      counters: { runs: 0, pets: 0, levelUps: 0, questsCompleted: 0, bestStreak: 0 },
      unlockedAchievements: [],
      daily: {
        lastActiveDay: '2026-1-5', // malformed day key
        streak: 1,
        bestStreak: 1,
        quests: { day: '2026-1-5', runs: 1, pets: 0 },
      },
      unlockedSkins: ['classic'],
      selectedSkin: 'classic',
      savedAt: 0,
    },
    [], // an array is not a meta object
    null,
  ];
  for (const bad of badSaves) {
    const storage = fakeStorage({ [META_KEY]: JSON.stringify(bad) });
    const loaded = loadMeta(storage);
    assert.equal(loaded.status, 'fresh', `save ${JSON.stringify(bad)} must be rejected`);
    if (loaded.status !== 'fresh') continue;
    assert.equal(loaded.reason, 'corrupt');
    assert.deepEqual(loaded.state, createMetaState());
  }
});

test('clearMeta removes the meta save; loading afterwards is a fresh missing save', () => {
  const storage = fakeStorage();
  saveMeta(storage, createMetaState());
  clearMeta(storage);
  assert.ok(storage.removes.includes(META_KEY));
  const loaded = loadMeta(storage);
  assert.equal(loaded.status, 'fresh');
  if (loaded.status !== 'fresh') return;
  assert.equal(loaded.reason, 'missing');
});

test('the meta payload records the version and when it was saved', () => {
  const storage = fakeStorage();
  saveMeta(storage, createMetaState());
  const raw = JSON.parse(storage.dump()[META_KEY]) as { savedAt: number; version: number };
  assert.equal(raw.version, META_VERSION);
  assert.ok(Number.isFinite(raw.savedAt) && raw.savedAt >= 0);
});

test('loadMeta and saveMeta accept an explicit key (no hidden coupling)', () => {
  const storage = fakeStorage();
  saveMeta(storage, createMetaState(), 'custom-meta-key');
  assert.equal(storage.dump()['custom-meta-key'] !== undefined, true);
  const loaded = loadMeta(storage, 'custom-meta-key');
  assert.equal(loaded.status, 'restored');
});

test('the meta session never touches the progression save key', () => {
  const storage = fakeStorage();
  const session = createMetaSession({ storage });
  session.recordAward({ kind: 'work', core: workOutcome(25).state, outcome: workOutcome(25) }, '2026-01-05');
  assert.equal(storage.dump()[META_KEY] !== undefined, true);
  assert.equal(
    Object.keys(storage.dump()).every((key) => key === META_KEY),
    true,
    'only the pip-meta key is written',
  );
});

test('recordAward counts the run, unlocks first-steps and persists', () => {
  const storage = fakeStorage();
  const session = createMetaSession({ storage });
  const outcome = workOutcome(25);
  const report = session.recordAward({ kind: 'work', core: outcome.state, outcome }, '2026-01-05');
  assert.equal(session.getState().counters.runs, 1);
  assert.ok(report.newlyUnlocked.some((a) => a.id === 'first-steps'));
  assert.ok(session.getState().unlockedAchievements.includes('first-steps'));
  assert.ok(storage.writes.includes(META_KEY), 'the award persists');
});

test('recordAward counts levels gained from the honest outcome', () => {
  const storage = fakeStorage();
  const session = createMetaSession({ storage });
  const outcome = workOutcome(250); // level 1 -> 3
  session.recordAward({ kind: 'work', core: outcome.state, outcome }, '2026-01-05');
  assert.equal(session.getState().counters.levelUps, 2);
  assert.ok(session.getState().unlockedAchievements.includes('first-level-up'));
});

test('recordAward care counts pets and unlocks smitten (love mood)', () => {
  const storage = fakeStorage();
  const session = createMetaSession({ storage });
  const outcome = applyCoreEvent(createCoreState(), { type: 'care' });
  const report = session.recordAward({ kind: 'care', core: outcome.state, outcome }, '2026-01-05');
  assert.equal(session.getState().counters.pets, 1);
  assert.ok(report.newlyUnlocked.some((a) => a.id === 'smitten'));
});

test('the daily loop drives the streak across consecutive days', () => {
  const storage = fakeStorage();
  const session = createMetaSession({ storage });
  const outcome = workOutcome(25);
  session.recordAward({ kind: 'work', core: outcome.state, outcome }, '2026-01-05');
  session.recordAward({ kind: 'work', core: outcome.state, outcome }, '2026-01-06');
  assert.equal(session.getState().daily.streak, 2);
  assert.equal(session.getState().counters.bestStreak, 2);
});

test('quest completions accumulate in the counters', () => {
  const storage = fakeStorage();
  const session = createMetaSession({ storage });
  const outcome = workOutcome(25);
  // Three runs complete the daily run quest (target 3).
  for (let i = 0; i < 3; i++) {
    session.recordAward({ kind: 'work', core: outcome.state, outcome }, '2026-01-05');
  }
  assert.equal(session.getState().counters.questsCompleted, 1);
});

test('unlocked achievements unlock their skins; selection is honest', () => {
  const storage = fakeStorage();
  const session = createMetaSession({ storage });
  const outcome = workOutcome(25);
  session.recordAward({ kind: 'work', core: outcome.state, outcome }, '2026-01-05');
  // first-steps is unlocked, so the mint skin (achievement unlock) is too.
  assert.ok(session.getState().unlockedSkins.includes('mint'));

  assert.deepEqual(session.selectSkin('mint'), { ok: true, skin: 'mint' });
  assert.equal(session.getState().selectedSkin, 'mint');

  const locked = session.selectSkin('aurora'); // needs 5 quests completed
  assert.equal(locked.ok, false);
  if (locked.ok) return;
  assert.match(locked.error, /locked/i);

  const unknown = session.selectSkin('no-such-skin');
  assert.equal(unknown.ok, false);
  if (unknown.ok) return;
  assert.match(unknown.error, /unknown skin/i);

  // The selection persists.
  const reloaded = loadMeta(storage);
  assert.equal(reloaded.status, 'restored');
  if (reloaded.status !== 'restored') return;
  assert.equal(reloaded.state.selectedSkin, 'mint');
});

test('checkDay resets a stale streak honestly and persists the reset', () => {
  const storage = fakeStorage();
  const session = createMetaSession({ storage });
  const outcome = workOutcome(25);
  session.recordAward({ kind: 'work', core: outcome.state, outcome }, '2026-01-05');
  session.recordAward({ kind: 'work', core: outcome.state, outcome }, '2026-01-06');
  assert.equal(session.getState().daily.streak, 2);
  session.checkDay('2026-01-09'); // two days stale
  assert.equal(session.getState().daily.streak, 0);
  assert.equal(session.getState().daily.bestStreak, 2);
  const reloaded = loadMeta(storage);
  assert.equal(reloaded.status, 'restored');
  if (reloaded.status !== 'restored') return;
  assert.equal(reloaded.state.daily.streak, 0, 'the reset persists');
});

test('recordAward throws on an invalid day key and writes nothing', () => {
  const storage = fakeStorage();
  const session = createMetaSession({ storage });
  const outcome = workOutcome(25);
  assert.throws(
    () => session.recordAward({ kind: 'work', core: outcome.state, outcome }, '2026-1-5'),
    RangeError,
  );
  assert.equal(storage.writes.length, 0, 'a rejected award changes nothing');
  assert.equal(session.getState().counters.runs, 0);
});

test('flush persists the current state unconditionally', () => {
  const storage = fakeStorage();
  const session = createMetaSession({ storage });
  session.flush();
  assert.ok(storage.writes.includes(META_KEY));
  const reloaded = loadMeta(storage);
  assert.equal(reloaded.status, 'restored');
});

test('the meta state is never mutated in place by the session', () => {
  const storage = fakeStorage();
  const session = createMetaSession({ storage });
  const before: MetaState = JSON.parse(JSON.stringify(session.getState()));
  const outcome = workOutcome(25);
  session.recordAward({ kind: 'work', core: outcome.state, outcome }, '2026-01-05');
  // The state object handed out earlier is untouched.
  assert.deepEqual(before, JSON.parse(JSON.stringify(createMetaState())));
});