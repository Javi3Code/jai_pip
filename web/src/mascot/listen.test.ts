// Unit tests for the pure listening-level shaping (./listen.ts): real RMS
// measurement, attack/release smoothing, subtle pose reaction and the
// documented preview-only pulse.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  LISTEN,
  ZERO_LISTENING_REACTION,
  bufferRms,
  listeningReaction,
  normalizeLevel,
  previewListeningLevel,
  stepLevel,
} from './listen.ts';

test('bufferRms measures the real input and is safe on empty/bad buffers', () => {
  assert.equal(bufferRms([]), 0);
  assert.equal(bufferRms([0, 0, 0, 0]), 0);
  const half = bufferRms([0.5, -0.5, 0.5, -0.5]);
  assert.ok(Math.abs(half - 0.5) < 1e-12);
  assert.equal(bufferRms([Number.NaN, Number.POSITIVE_INFINITY]), 0);
});

test('normalizeLevel maps RMS to 0..1 bounded', () => {
  assert.equal(normalizeLevel(0), 0);
  assert.equal(normalizeLevel(-1), 0);
  assert.equal(normalizeLevel(Number.NaN), 0);
  assert.equal(normalizeLevel(LISTEN.fullScaleRms), 1);
  assert.equal(normalizeLevel(LISTEN.fullScaleRms * 10), 1);
  const mid = normalizeLevel(LISTEN.fullScaleRms / 2);
  assert.ok(mid > 0 && mid < 1);
});

test('stepLevel rises faster than it falls (attack > release) and stays bounded', () => {
  const dt = 1 / 60;
  const up = stepLevel(0, 1, dt);
  const down = 1 - stepLevel(1, 0, dt);
  assert.ok(up > down, `attack ${up} should exceed release ${down}`);
  assert.equal(stepLevel(0.3, 1, 0), 0.3, 'non-positive dt is untouched');
  assert.equal(stepLevel(0.3, 1, -1), 0.3);
  assert.ok(stepLevel(0, 5, dt) <= 1, 'targets clamp to 0..1');
  assert.ok(stepLevel(-1, 1, dt) >= 0);
});

test('previewListeningLevel is a deterministic bounded cyclic pulse', () => {
  assert.equal(previewListeningLevel(600), previewListeningLevel(600));
  assert.equal(previewListeningLevel(Number.NaN), 0);
  let min = 1;
  let max = 0;
  for (let t = 0; t <= LISTEN.previewPeriodMs; t += 25) {
    const v = previewListeningLevel(t);
    assert.ok(v >= LISTEN.previewFloor - 1e-12 && v <= LISTEN.previewPeak + 1e-12);
    min = Math.min(min, v);
    max = Math.max(max, v);
  }
  const period = LISTEN.previewPeriodMs;
  assert.equal(previewListeningLevel(0), previewListeningLevel(period), 'periodic');
  assert.ok(max > 0.8 && max - min > 0.5, `preview pulse is alive, min=${min} max=${max}`);
});

test('listeningReaction is zero at rest and rises proportionally to the level', () => {
  assert.deepEqual(listeningReaction(0), ZERO_LISTENING_REACTION);
  assert.deepEqual(listeningReaction(Number.NaN), ZERO_LISTENING_REACTION);
  const full = listeningReaction(1);
  assert.equal(full.micBoost, LISTEN.micBoost);
  assert.equal(full.glow, LISTEN.glow);
  assert.equal(full.eyeWiden, LISTEN.eyeWiden);
  assert.equal(full.mouthOpen, LISTEN.mouthOpen);
  const half = listeningReaction(0.5);
  assert.ok(Math.abs(half.mouthOpen - full.mouthOpen / 2) < 1e-12);
  for (const value of [full.micBoost, full.glow, full.eyeWiden, full.mouthOpen]) {
    assert.ok(value > 0, 'reaction is a subtle positive boost');
  }
});
