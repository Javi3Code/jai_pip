// Unit tests for the persistent local save (C5, S8/S10).
// The storage is INJECTABLE (a fake Map-backed storage here) so the module
// stays pure and testable; the honesty invariant is load-bearing: a
// corrupt/missing save falls back to a FRESH state honestly — never a
// fabricated progression.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  clearCore,
  createCoreState,
  loadCore,
  saveCore,
  type ProgressStorage,
} from './save.ts';
import { applyCoreEvent } from './core.ts';
import { BOND, SAVE_KEY, SAVE_VERSION } from './constants.ts';
import { levelFromXp } from './progression.ts';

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

/** A core state with some honest progression in it. */
function progressedState() {
  let state = createCoreState();
  state = applyCoreEvent(state, { type: 'completedWork', xp: 250 }).state; // level 3
  state = applyCoreEvent(state, { type: 'care' }).state; // love mood
  return state;
}

test('save round-trip: write then read restores the exact state', () => {
  const storage = fakeStorage();
  const state = progressedState();
  saveCore(storage, state);
  const loaded = loadCore(storage);
  assert.equal(loaded.status, 'restored');
  if (loaded.status !== 'restored') return;
  assert.deepEqual(loaded.state, state);
  assert.ok(storage.writes.includes(SAVE_KEY), 'the save is written under the contract key');
});

test('a missing save falls back to a fresh state honestly (reason: missing)', () => {
  const loaded = loadCore(fakeStorage());
  assert.equal(loaded.status, 'fresh');
  if (loaded.status !== 'fresh') return;
  assert.equal(loaded.reason, 'missing');
  assert.deepEqual(loaded.state, createCoreState(), 'a fresh fallback is never fabricated progression');
});

test('corrupt JSON falls back to a fresh state (reason: corrupt)', () => {
  const storage = fakeStorage({ [SAVE_KEY]: '{not json' });
  const loaded = loadCore(storage);
  assert.equal(loaded.status, 'fresh');
  if (loaded.status !== 'fresh') return;
  assert.equal(loaded.reason, 'corrupt');
  assert.deepEqual(loaded.state, createCoreState());
});

test('an unsupported save version falls back honestly (reason: unsupported-version)', () => {
  const storage = fakeStorage({
    [SAVE_KEY]: JSON.stringify({ version: SAVE_VERSION + 99, xp: 9999, level: 42 }),
  });
  const loaded = loadCore(storage);
  assert.equal(loaded.status, 'fresh');
  if (loaded.status !== 'fresh') return;
  assert.equal(loaded.reason, 'unsupported-version');
});

test('a save whose level contradicts its XP is corrupt, not trusted', () => {
  const storage = fakeStorage({
    [SAVE_KEY]: JSON.stringify({
      version: SAVE_VERSION,
      xp: 0,
      level: 9, // 0 XP is level 1 — the save lies
      mood: 'neutral',
      moodTime: 0,
      bond: 0,
      savedAt: 0,
    }),
  });
  const loaded = loadCore(storage);
  assert.equal(loaded.status, 'fresh');
  if (loaded.status !== 'fresh') return;
  assert.equal(loaded.reason, 'corrupt');
});

test('invalid field values are corrupt: bad mood, negative XP, out-of-range bond', () => {
  const base = {
    version: SAVE_VERSION,
    xp: 100,
    level: levelFromXp(100),
    mood: 'neutral',
    moodTime: 0,
    bond: 10,
    savedAt: 12345,
  };
  const badSaves: unknown[] = [
    { ...base, mood: 'ecstatic' }, // unknown mood
    { ...base, xp: -5 }, // negative XP
    { ...base, moodTime: NaN }, // NaN mood clock
    { ...base, bond: BOND.max + 1 }, // bond above the max
    { ...base, bond: -1 }, // negative bond
    { ...base, savedAt: -1 }, // impossible timestamp
    [], // an array is not a save object
    null,
  ];
  for (const bad of badSaves) {
    const storage = fakeStorage({ [SAVE_KEY]: JSON.stringify(bad) });
    const loaded = loadCore(storage);
    assert.equal(loaded.status, 'fresh', `save ${JSON.stringify(bad)} must be rejected`);
    if (loaded.status !== 'fresh') continue;
    assert.equal(loaded.reason, 'corrupt');
    assert.deepEqual(loaded.state, createCoreState());
  }
});

test('clearCore removes the save; loading afterwards is a fresh missing save', () => {
  const storage = fakeStorage();
  saveCore(storage, progressedState());
  clearCore(storage);
  assert.ok(storage.removes.includes(SAVE_KEY));
  const loaded = loadCore(storage);
  assert.equal(loaded.status, 'fresh');
  if (loaded.status !== 'fresh') return;
  assert.equal(loaded.reason, 'missing');
});

test('the saved payload records when it was saved', () => {
  const storage = fakeStorage();
  saveCore(storage, createCoreState());
  const raw = JSON.parse(storage.dump()[SAVE_KEY]) as { savedAt: number; version: number };
  assert.equal(raw.version, SAVE_VERSION);
  assert.ok(Number.isFinite(raw.savedAt) && raw.savedAt >= 0);
});

test('loadCore and saveCore accept an explicit key (no hidden coupling)', () => {
  const storage = fakeStorage();
  saveCore(storage, progressedState(), 'custom-key');
  assert.equal(storage.dump()['custom-key'] !== undefined, true);
  const loaded = loadCore(storage, 'custom-key');
  assert.equal(loaded.status, 'restored');
});