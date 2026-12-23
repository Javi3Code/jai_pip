// Unit test for the pure speech-rhythm helper (PIP-09 T1, S2): the mouth
// open factor as a deterministic function of elapsed time and audio duration.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { SPEECH_SYLLABLES_PER_SECOND, speechOpenFactor } from './rhythm.ts';

test('the speech cadence is a positive rate', () => {
  assert.ok(SPEECH_SYLLABLES_PER_SECOND > 0);
});

test('non-positive or non-finite duration yields no rhythm', () => {
  assert.equal(speechOpenFactor(100, 0), 0);
  assert.equal(speechOpenFactor(100, -5), 0);
  assert.equal(speechOpenFactor(100, NaN), 0);
  assert.equal(speechOpenFactor(100, Infinity), 0);
});

test('factor stays within [0, 1] across the utterance', () => {
  const durationMs = 2300;
  for (let t = 0; t <= durationMs; t += 17) {
    const f = speechOpenFactor(t, durationMs);
    assert.ok(f >= 0 && f <= 1, `factor ${f} out of range at t=${t}`);
  }
});

test('deterministic: the same elapsed and duration always give the same factor', () => {
  assert.equal(speechOpenFactor(777, 2000), speechOpenFactor(777, 2000));
});

test('the mouth actually moves: the factor varies over time', () => {
  const durationMs = 2000;
  let min = 1;
  let max = 0;
  for (let t = 0; t <= durationMs; t += 10) {
    const f = speechOpenFactor(t, durationMs);
    min = Math.min(min, f);
    max = Math.max(max, f);
  }
  assert.ok(max > 0.5, `expected a clearly open mouth at some point, max=${max}`);
  assert.ok(max - min > 0.4, `expected open/closed variation, min=${min} max=${max}`);
});

test('starts closed and ends closed (fades in and out with the audio)', () => {
  const durationMs = 1500;
  assert.equal(speechOpenFactor(0, durationMs), 0);
  assert.equal(speechOpenFactor(durationMs, durationMs), 0);
});

test('elapsed outside the utterance clamps to the start/end values', () => {
  const durationMs = 1500;
  assert.equal(speechOpenFactor(-500, durationMs), speechOpenFactor(0, durationMs));
  assert.equal(
    speechOpenFactor(durationMs + 900, durationMs),
    speechOpenFactor(durationMs, durationMs),
  );
});

test('the envelope is driven by the audio duration, not a baked constant', () => {
  // The same moment in time fades differently depending on how long the
  // utterance is: near the end of a short one vs mid-utterance of a long one.
  const short = speechOpenFactor(790, 800);
  const long = speechOpenFactor(790, 4000);
  assert.ok(short < long, `expected ${short} < ${long}`);
});

test('the rhythm spans the whole audio duration', () => {
  // A long utterance is still animating just before its end (outside the
  // fade-out window) — the oscillation follows the audio, not a fixed burst.
  assert.ok(speechOpenFactor(3300, 4000) > 0);
});