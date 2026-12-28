// Unit tests for the deterministic visual-validation URL query overrides:
// pure parsing, off by default, known states/skins/evolution stages only,
// unknown values ignored.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { EVOLUTION, SKINS } from './contract.ts';
import { MASCOT_STATES } from './state.ts';
import { NO_PREVIEW_OVERRIDES, hasPreviewOverrides, parsePreviewQuery } from './preview.ts';

test('no query → no overrides (off by default)', () => {
  assert.deepEqual(parsePreviewQuery(''), NO_PREVIEW_OVERRIDES);
  assert.deepEqual(parsePreviewQuery('?'), NO_PREVIEW_OVERRIDES);
  assert.equal(hasPreviewOverrides(parsePreviewQuery('')), false);
});

test('every named state is reachable by ?pip-state=<state>', () => {
  for (const state of MASCOT_STATES) {
    assert.deepEqual(parsePreviewQuery(`?pip-state=${state}`), {
      state,
      reducedMotion: null,
      skin: null,
      evolution: null,
    });
  }
  assert.equal(parsePreviewQuery('pip-state=error').state, 'error'); // "?" optional
});

test('an unknown state is ignored, never guessed', () => {
  for (const bad of ['', 'dancing', 'IDLE', 'prompt_open', 'prompt-open ']) {
    assert.equal(parsePreviewQuery(`?pip-state=${encodeURIComponent(bad)}`).state, null, bad);
  }
  assert.equal(parsePreviewQuery('?pip-state=idle&pip-state=error').state, 'idle');
});

test('reduced-motion override accepts 1/true/0/false only', () => {
  assert.equal(parsePreviewQuery('?pip-reduced-motion=1').reducedMotion, true);
  assert.equal(parsePreviewQuery('?pip-reduced-motion=true').reducedMotion, true);
  assert.equal(parsePreviewQuery('?pip-reduced-motion=0').reducedMotion, false);
  assert.equal(parsePreviewQuery('?pip-reduced-motion=false').reducedMotion, false);
  for (const bad of ['yes', '2', '', 'on']) {
    assert.equal(parsePreviewQuery(`?pip-reduced-motion=${bad}`).reducedMotion, null, bad);
  }
});

test('every real skin and evolution stage is reachable; unknown ids are ignored', () => {
  for (const skin of SKINS.ids) {
    assert.equal(parsePreviewQuery(`?pip-skin=${skin}`).skin, skin);
  }
  for (const stage of EVOLUTION.names) {
    assert.equal(parsePreviewQuery(`?pip-evolution=${stage}`).evolution, stage);
  }
  for (const bad of ['', 'neon', 'CLASSIC', 'classic ']) {
    assert.equal(parsePreviewQuery(`?pip-skin=${encodeURIComponent(bad)}`).skin, null, bad);
  }
  for (const bad of ['', 'zenith2', 'PULSE', 'pulse ']) {
    assert.equal(
      parsePreviewQuery(`?pip-evolution=${encodeURIComponent(bad)}`).evolution,
      null,
      bad,
    );
  }
});

test('unknown parameters are ignored and all axes combine', () => {
  assert.deepEqual(
    parsePreviewQuery(
      '?foo=bar&pip-state=listening&pip-reduced-motion=1&pip-skin=midnight&pip-evolution=surge',
    ),
    { state: 'listening', reducedMotion: true, skin: 'midnight', evolution: 'surge' },
  );
  assert.equal(hasPreviewOverrides(parsePreviewQuery('?foo=1')), false);
  assert.equal(hasPreviewOverrides(parsePreviewQuery('?pip-skin=classic')), true);
});
