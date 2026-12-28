// Unit tests for the pure speech articulation envelope (./speak.ts): real
// drive tied to the audio window, the documented preview-only simulation,
// and the steady reduced-motion hold.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { SPEECH, previewSpeechOpen, speakAt } from './speak.ts';

const START = 1000;

function sample(drive: Parameters<typeof speakAt>[0], reduced = false) {
  let min = 1;
  let max = 0;
  for (let now = START; now <= START + drive.durationMs; now += 10) {
    const art = speakAt(drive, now, reduced);
    assert.ok(art.open >= 0 && art.open <= 1, `open ${art.open} out of range`);
    min = Math.min(min, art.open);
    max = Math.max(max, art.open);
  }
  return { min, max };
}

test('a real drive only articulates inside its audio window', () => {
  const drive = { durationMs: 2000, startedAtMs: START };
  assert.equal(speakAt(drive, START, false).open, 0, 'closed at the start');
  assert.equal(speakAt(drive, START + 2000, false).open, 0, 'closed at the end');
  assert.equal(speakAt(drive, START - 400, false).open, 0, 'closed before the start');
  assert.equal(speakAt(drive, START + 4000, false).open, 0, 'closed after the end');
  const { min, max } = sample(drive);
  assert.ok(max > 0.5, `expected a clearly open mouth, max=${max}`);
  assert.ok(max - min > 0.4, `expected open/closed variation, min=${min} max=${max}`);
});

test('no valid duration yields no rhythm (never a faked utterance)', () => {
  for (const durationMs of [0, -100, Number.NaN, Number.POSITIVE_INFINITY]) {
    const art = speakAt({ durationMs, startedAtMs: START }, START, false);
    assert.equal(art.open, 0, String(durationMs));
    assert.equal(art.preview, false);
  }
});

test('mouthScale opens from the base smile scale; deterministic', () => {
  const drive = { durationMs: 1500, startedAtMs: START };
  const a = speakAt(drive, START + 500, false, 1.2);
  const b = speakAt(drive, START + 500, false, 1.2);
  assert.deepEqual(a, b);
  assert.ok(Math.abs(a.mouthScale - (1.2 + a.open * SPEECH.openSpan)) < 1e-12);
  assert.equal(a.ease, SPEECH.ease);
  assert.equal(a.preview, false);
  assert.ok(SPEECH.ease > 0 && SPEECH.openSpan > 0);
});

test('the preview drive is marked preview-only and cycles talk/rest', () => {
  const drive = { durationMs: 0, startedAtMs: 0, preview: true };
  const a = speakAt(drive, 500, false);
  const b = speakAt(drive, 500, false);
  assert.deepEqual(a, b, 'deterministic');
  assert.equal(a.preview, true, 'preview flag survives — never claims real audio');
  const period = SPEECH.previewWindowMs + SPEECH.previewRestMs;
  // During the synthetic utterance the mouth articulates.
  let min = 1;
  let max = 0;
  for (let t = 0; t <= SPEECH.previewWindowMs; t += 10) {
    const v = previewSpeechOpen(t);
    assert.ok(v >= 0 && v <= 1);
    min = Math.min(min, v);
    max = Math.max(max, v);
  }
  assert.ok(max > 0.5 && max - min > 0.4, `preview talks, min=${min} max=${max}`);
  // The rest gap between simulated utterances is closed and periodic.
  assert.equal(previewSpeechOpen(SPEECH.previewWindowMs + 100), 0);
  assert.equal(previewSpeechOpen(SPEECH.previewWindowMs + 100 + period), 0);
  assert.equal(previewSpeechOpen(17), previewSpeechOpen(17 + period));
});

test('reduced motion holds a steady speaking mouth (no oscillation)', () => {
  const real = { durationMs: 2000, startedAtMs: START };
  for (let now = START + 1; now < START + 2000; now += 37) {
    assert.equal(speakAt(real, now, true).open, SPEECH.reducedOpen);
  }
  assert.ok(SPEECH.reducedOpen > 0 && SPEECH.reducedOpen < 1, 'still reads speaking');
  // Inside the synthetic utterance the preview also holds steady; its rest
  // gap and edges are pinned closed by the boundary tests below.
  for (const now of [500, 1500, 3000]) {
    assert.equal(speakAt({ durationMs: 0, preview: true }, now, true).open, SPEECH.reducedOpen);
  }
  assert.equal(speakAt({ durationMs: 0, startedAtMs: 0 }, START, true).open, 0, 'no audio, no mouth');
});

test('window edges are closed before the reduced-motion branch (both modes)', () => {
  const drive = { durationMs: 2000, startedAtMs: START };
  for (const reduced of [false, true]) {
    // Before the window: closed even under reduced motion.
    for (const now of [START - 500, START - 1]) {
      assert.equal(speakAt(drive, now, reduced).open, 0, `before start (reduced=${reduced}) at ${now}`);
    }
    // At/after the window edges: closed even under reduced motion.
    for (const now of [START, START + 2000, START + 2001, START + 5000]) {
      assert.equal(speakAt(drive, now, reduced).open, 0, `edge/after (reduced=${reduced}) at ${now}`);
    }
    // Invalid duration: closed, never a fabricated rhythm.
    assert.equal(speakAt({ durationMs: 0, startedAtMs: START }, START + 100, reduced).open, 0);
    assert.equal(speakAt({ durationMs: Number.NaN, startedAtMs: START }, START + 100, reduced).open, 0);
  }
  // Inside the window: reduced motion holds steady; normal mode articulates.
  assert.equal(speakAt(drive, START + 1000, true).open, SPEECH.reducedOpen);
  assert.ok(speakAt(drive, START + 250, false).open > 0, 'normal mode opens inside the window');
});

test('the preview rest gap is closed even under reduced motion; inside it holds steady', () => {
  const drive = { durationMs: 0, startedAtMs: 0, preview: true };
  const period = SPEECH.previewWindowMs + SPEECH.previewRestMs;
  for (const reduced of [false, true]) {
    for (const now of [
      SPEECH.previewWindowMs,
      SPEECH.previewWindowMs + 100,
      SPEECH.previewWindowMs + SPEECH.previewRestMs - 1,
      period + SPEECH.previewWindowMs + 50,
    ]) {
      assert.equal(speakAt(drive, now, reduced).open, 0, `rest gap (reduced=${reduced}) at ${now}`);
    }
  }
  assert.equal(speakAt(drive, 500, true).open, SPEECH.reducedOpen, 'inside synthetic utterance steady');
  assert.equal(speakAt(drive, Number.NaN, true).open, 0, 'invalid clock closes honestly');
});
