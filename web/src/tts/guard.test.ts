// Unit test for the pure utterance guard (R4-001 regression): generation and
// handle bookkeeping only — no DOM, no fetch, no audio device.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { createUtteranceGuard, type UtteranceGuard } from './guard.ts';
import type { WavPlayback } from './player.ts';

/** Fake playback handle that counts stop() calls. */
function fakeHandle(): WavPlayback & { stops: number } {
  return { durationMs: 1000, stops: 0, stop() { this.stops += 1; } };
}

test('begin() stops every live handle and invalidates the previous generation', () => {
  const guard: UtteranceGuard = createUtteranceGuard();
  const first = guard.begin();
  const handle = fakeHandle();
  assert.equal(guard.adopt(first, handle), true);

  const second = guard.begin();
  assert.equal(handle.stops, 1, 'the previous live handle is stopped');
  assert.equal(guard.isCurrent(first), false, 'the previous generation is invalidated');
  assert.equal(guard.isCurrent(second), true);
  assert.equal(guard.liveCount(), 0, 'no handle survives the new generation');
});

test('a stale token cannot adopt a handle; the caller owns stopping it', () => {
  const guard = createUtteranceGuard();
  const stale = guard.begin();
  guard.begin(); // superseded before the first utterance's audio resolves

  const late = fakeHandle();
  assert.equal(guard.adopt(stale, late), false, 'an orphaned utterance never registers');
  assert.equal(guard.liveCount(), 0);
  assert.equal(late.stops, 0, 'the guard does not stop a handle it never adopted');
});

test('stopAll() stops every live handle and invalidates the generation', () => {
  const guard = createUtteranceGuard();
  const token = guard.begin();
  const handle = fakeHandle();
  assert.equal(guard.adopt(token, handle), true);

  guard.stopAll();
  assert.equal(handle.stops, 1);
  assert.equal(guard.isCurrent(token), false, 'an in-flight continuation cannot resurrect');
  assert.equal(guard.liveCount(), 0);
});

test('release() drops the live handle of a naturally ended utterance without stopping it', () => {
  const guard = createUtteranceGuard();
  const token = guard.begin();
  const handle = fakeHandle();
  assert.equal(guard.adopt(token, handle), true);

  guard.release(token);
  assert.equal(guard.liveCount(), 0);
  assert.equal(handle.stops, 0, 'natural end is not a stop');
  assert.equal(guard.isCurrent(token), true, 'release keeps the generation current');
});

test('R4-001: a second utterance in flight leaves exactly one live handle and the orphan cannot end the newer one', () => {
  const guard = createUtteranceGuard();

  // First utterance starts; its TTS request is still in flight.
  const first = guard.begin();
  // Second utterance starts while the first is in flight.
  const second = guard.begin();

  // First utterance resolves late: its token is stale, so it never adopts.
  const orphanHandle = fakeHandle();
  assert.equal(guard.adopt(first, orphanHandle), false);
  orphanHandle.stop(); // the caller stops the orphaned handle

  // Second utterance resolves and adopts.
  const liveHandle = fakeHandle();
  assert.equal(guard.adopt(second, liveHandle), true);
  assert.equal(guard.liveCount(), 1, 'exactly one live handle remains');

  // The orphan's onEnded must not end the newer utterance.
  assert.equal(guard.isCurrent(first), false, 'orphan onEnded is ignored');
  assert.equal(guard.isCurrent(second), true, 'the newer utterance is untouched');

  // The newer utterance ends naturally.
  guard.release(second);
  assert.equal(guard.liveCount(), 0);
  assert.equal(liveHandle.stops, 0);
});

test('R4-001: toggling off during an in-flight request leaves nothing playing', () => {
  const guard = createUtteranceGuard();
  const token = guard.begin(); // request in flight, no handle yet

  guard.stopAll(); // toggle off

  // The in-flight continuation resolves after the toggle-off.
  const late = fakeHandle();
  assert.equal(guard.adopt(token, late), false, 'the continuation cannot resurrect audio');
  late.stop();
  assert.equal(guard.liveCount(), 0, 'nothing is playing');
});
