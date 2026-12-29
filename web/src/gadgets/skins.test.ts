// Unit tests for the skins rack gadget (D3).
// The pure part — `nextUnlockedSkin` — decides the honest cycle target and
// is unit-tested; the DOM wiring in App.tsx is thin and untested by design
// (same split as the copy gadget). A press with nothing to switch to, or a
// refused selection, is an honest failure naming the component — never a
// fake switch.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { SKINS_GADGET_ID, createSkinsGadget, nextUnlockedSkin } from './skins.ts';

const ORDER = ['classic', 'mint', 'sunset', 'midnight', 'aurora'];

test('nextUnlockedSkin cycles to the next unlocked skin in table order', () => {
  assert.equal(nextUnlockedSkin('classic', ['classic', 'mint'], ORDER), 'mint');
  assert.equal(nextUnlockedSkin('mint', ['classic', 'mint'], ORDER), 'classic', 'it wraps');
});

test('nextUnlockedSkin skips locked skins', () => {
  // Only classic and midnight unlocked: the cycle never lands on sunset.
  const landed = [
    nextUnlockedSkin('classic', ['classic', 'midnight'], ORDER),
    nextUnlockedSkin('midnight', ['classic', 'midnight'], ORDER),
  ];
  assert.deepEqual(landed, ['midnight', 'classic']);
});

test('nextUnlockedSkin returns null when there is no OTHER unlocked skin', () => {
  assert.equal(nextUnlockedSkin('classic', ['classic'], ORDER), null);
});

test('nextUnlockedSkin falls back to the first unlocked skin from null or a stale current', () => {
  assert.equal(nextUnlockedSkin(null, ['classic', 'mint'], ORDER), 'classic');
  assert.equal(nextUnlockedSkin('aurora', ['classic', 'mint'], ORDER), 'classic');
});

test('nextUnlockedSkin ignores unknown ids in the unlocked list', () => {
  assert.equal(nextUnlockedSkin('classic', ['classic', 'no-such-skin'], ORDER), null);
});

test('the gadget press selects the next unlocked skin', () => {
  const selected: string[] = [];
  const failures: string[] = [];
  const gadget = createSkinsGadget({
    getSelection: () => ({ selected: 'classic', unlocked: ['classic', 'mint'] }),
    getOrder: () => ORDER,
    select: (id) => {
      selected.push(id);
      return { ok: true as const };
    },
    reportFailure: (error) => failures.push(error),
  });
  assert.equal(gadget.id, SKINS_GADGET_ID);
  gadget.onPress();
  assert.deepEqual(selected, ['mint']);
  assert.deepEqual(failures, []);
});

test('the gadget press with nothing to switch to is an honest failure', () => {
  const selected: string[] = [];
  const failures: string[] = [];
  const gadget = createSkinsGadget({
    getSelection: () => ({ selected: 'classic', unlocked: ['classic'] }),
    getOrder: () => ORDER,
    select: (id) => {
      selected.push(id);
      return { ok: true as const };
    },
    reportFailure: (error) => failures.push(error),
  });
  gadget.onPress();
  assert.deepEqual(selected, [], 'nothing is selected');
  assert.equal(failures.length, 1);
  assert.match(failures[0], /skins gadget/);
  // S4: the honest message text stays intact — it surfaces at the rack
  // status region, never softened, never reworded.
  assert.equal(
    failures[0],
    'skins gadget: no other skins unlocked yet — earn achievements, keep a streak and complete quests to unlock more',
  );
});

test('a refused selection surfaces as an honest failure, never a fake switch', () => {
  const failures: string[] = [];
  const gadget = createSkinsGadget({
    getSelection: () => ({ selected: 'classic', unlocked: ['classic', 'mint'] }),
    getOrder: () => ORDER,
    select: () => ({ ok: false as const, error: 'skins: "mint" is locked' }),
    reportFailure: (error) => failures.push(error),
  });
  gadget.onPress();
  assert.equal(failures.length, 1);
  assert.match(failures[0], /locked/);
});