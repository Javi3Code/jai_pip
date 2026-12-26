// Unit tests for the progression sfx module. Node has no WebAudio, so the
// honest behaviour is the one that matters most: an unavailable audio context
// is reported as "no sound played" — never a fake success.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { playSfx } from './sfx.ts';

test('playSfx reports honestly when WebAudio is unavailable (node)', () => {
  // In the node test runner there is no AudioContext: the module must return
  // false (no sound played) instead of pretending the sound played.
  assert.equal(playSfx('levelUp'), false);
  assert.equal(playSfx('xpGain'), false);
  assert.equal(playSfx('care'), false);
});

test('playSfx never throws for any kind', () => {
  for (const kind of ['xpGain', 'care', 'levelUp'] as const) {
    assert.doesNotThrow(() => playSfx(kind));
  }
});