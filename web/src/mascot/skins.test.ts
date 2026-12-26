// Unit tests for the skins/unlockables layer (D3, S1).
// A skin is a palette/accent variant ORTHOGONAL to the evolution form —
// the composition is evolution form x skin palette. Pure module: no
// three.js, no DOM. Unlock state persists in the meta save (../progression/
// meta.ts); selection is the pure `setSkin` here. Honesty: an unknown or
// locked skin is refused with a named error, never silently swapped.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { SKINS } from './contract.ts';
import {
  SKIN_TABLE,
  resolveUnlockedSkins,
  setSkin,
  skinById,
  type SkinUnlockContext,
} from './skins.ts';

const HEX = /^#[0-9a-f]{6}$/i;

test('the skin table is index-aligned with the SKINS tunables and complete', () => {
  assert.equal(SKIN_TABLE.length, SKINS.ids.length);
  const ids = new Set<string>();
  for (let i = 0; i < SKIN_TABLE.length; i++) {
    const skin = SKIN_TABLE[i];
    assert.equal(skin.id, SKINS.ids[i]);
    assert.equal(skin.name, SKINS.names[i]);
    assert.equal(skin.palette.body, SKINS.body[i]);
    assert.equal(skin.palette.visor, SKINS.visor[i]);
    assert.equal(skin.palette.accent, SKINS.accent[i]);
    assert.equal(skin.palette.mouth, SKINS.mouth[i]);
    assert.deepEqual(skin.unlock, SKINS.unlocks[i]);
    assert.equal(ids.has(skin.id), false, `duplicate skin id ${skin.id}`);
    ids.add(skin.id);
    for (const hex of [skin.palette.body, skin.palette.visor, skin.palette.accent, skin.palette.mouth]) {
      assert.match(hex, HEX, `skin ${skin.id} colour ${hex} must be a hex value`);
    }
  }
});

test('the classic skin is the contract palette and the default unlock', () => {
  const classic = skinById('classic');
  assert.ok(classic);
  assert.deepEqual(classic.unlock, { kind: 'default' });
});

test('skinById finds known ids and returns null for unknown ones', () => {
  assert.equal(skinById('mint')?.id, 'mint');
  assert.equal(skinById('no-such-skin'), null);
});

test('a fresh context unlocks only the default skin', () => {
  const ctx: SkinUnlockContext = { unlockedAchievements: [], bestStreak: 0, questsCompleted: 0 };
  assert.deepEqual(resolveUnlockedSkins(ctx), ['classic']);
});

test('an achievement unlock fires when its badge is unlocked', () => {
  const base: SkinUnlockContext = { unlockedAchievements: [], bestStreak: 0, questsCompleted: 0 };
  const withBadge: SkinUnlockContext = { ...base, unlockedAchievements: ['first-steps'] };
  assert.equal(resolveUnlockedSkins(base).includes('mint'), false);
  assert.equal(resolveUnlockedSkins(withBadge).includes('mint'), true);
});

test('a streak unlock fires at the threshold, not below it', () => {
  const base: SkinUnlockContext = { unlockedAchievements: [], bestStreak: 0, questsCompleted: 0 };
  const almost: SkinUnlockContext = { ...base, bestStreak: 2 };
  const reached: SkinUnlockContext = { ...base, bestStreak: 3 };
  assert.equal(resolveUnlockedSkins(almost).includes('midnight'), false);
  assert.equal(resolveUnlockedSkins(reached).includes('midnight'), true);
});

test('a quest unlock fires at the threshold, not below it', () => {
  const base: SkinUnlockContext = { unlockedAchievements: [], bestStreak: 0, questsCompleted: 0 };
  const almost: SkinUnlockContext = { ...base, questsCompleted: 4 };
  const reached: SkinUnlockContext = { ...base, questsCompleted: 5 };
  assert.equal(resolveUnlockedSkins(almost).includes('aurora'), false);
  assert.equal(resolveUnlockedSkins(reached).includes('aurora'), true);
});

test('resolveUnlockedSkins keeps table order and is pure', () => {
  const ctx: SkinUnlockContext = {
    unlockedAchievements: ['first-steps', 'century'],
    bestStreak: 3,
    questsCompleted: 5,
  };
  const unlocked = resolveUnlockedSkins(ctx);
  assert.deepEqual(unlocked, SKINS.ids.slice()); // everything, in table order
  const snapshot = JSON.parse(JSON.stringify(ctx));
  resolveUnlockedSkins(ctx);
  assert.deepEqual(ctx, snapshot);
});

test('setSkin selects an unlocked skin', () => {
  const result = setSkin('classic', 'mint', ['classic', 'mint']);
  assert.deepEqual(result, { ok: true, skin: 'mint' });
});

test('setSkin refuses an unknown skin honestly', () => {
  const result = setSkin('classic', 'no-such-skin', ['classic']);
  assert.equal(result.ok, false);
  if (result.ok) return;
  assert.match(result.error, /unknown skin/i);
  assert.match(result.error, /no-such-skin/);
});

test('setSkin refuses a locked skin honestly, never a silent swap', () => {
  const result = setSkin('classic', 'aurora', ['classic']);
  assert.equal(result.ok, false);
  if (result.ok) return;
  assert.match(result.error, /locked/i);
  assert.match(result.error, /aurora/);
});

test('setSkin is idempotent on the current selection and accepts a null current', () => {
  assert.deepEqual(setSkin('classic', 'classic', ['classic']), { ok: true, skin: 'classic' });
  assert.deepEqual(setSkin(null, 'classic', ['classic']), { ok: true, skin: 'classic' });
});