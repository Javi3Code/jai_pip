// Unit tests for the "copy last response" gadget (PIP-10 T1, S3/S4).
// The pure parts are tested here; the DOM clipboard adapter in App.tsx is
// thin and untested by design.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { COPY_GADGET_ID, copyLastResponse, createCopyGadget, type Clipboard } from './copy.ts';

/** A clipboard that records what it was asked to write. */
function recordingClipboard(sink: string[]): Clipboard {
  return {
    writeText: async (text: string) => {
      sink.push(text);
    },
  };
}

test('copyLastResponse writes the text and reports success', async () => {
  const written: string[] = [];
  const outcome = await copyLastResponse('the last response', recordingClipboard(written));
  assert.deepEqual(outcome, { ok: true });
  assert.deepEqual(written, ['the last response']);
});

test('copyLastResponse with an unavailable clipboard is an honest failure naming the component', async () => {
  const outcome = await copyLastResponse('the last response', null);
  assert.equal(outcome.ok, false);
  if (outcome.ok) return; // narrow for the assertion below
  assert.match(outcome.error, /copy gadget/, 'the failing component must be named');
  assert.match(outcome.error, /clipboard unavailable/);
});

test('copyLastResponse with a failing clipboard is an honest failure, never a fake success', async () => {
  const failing: Clipboard = {
    writeText: async () => {
      throw new Error('document is not focused');
    },
  };
  const outcome = await copyLastResponse('the last response', failing);
  assert.equal(outcome.ok, false);
  if (outcome.ok) return;
  assert.match(outcome.error, /copy gadget/, 'the failing component must be named');
  assert.match(outcome.error, /document is not focused/, 'the underlying detail is kept');
});

test('copyLastResponse with a synchronously throwing clipboard still fails honestly', async () => {
  const throwing: Clipboard = {
    writeText: (() => {
      throw new Error('clipboard locked');
    }) as Clipboard['writeText'],
  };
  const outcome = await copyLastResponse('the last response', throwing);
  assert.equal(outcome.ok, false);
  if (outcome.ok) return;
  assert.match(outcome.error, /copy gadget/);
  assert.match(outcome.error, /clipboard locked/);
});

test('copyLastResponse without a last response fails honestly instead of copying nothing', async () => {
  const written: string[] = [];
  for (const text of [null, '']) {
    const outcome = await copyLastResponse(text, recordingClipboard(written));
    assert.equal(outcome.ok, false);
    if (outcome.ok) continue;
    assert.match(outcome.error, /copy gadget/);
    assert.match(outcome.error, /no last response/);
  }
  assert.deepEqual(written, [], 'nothing is ever written when there is no response');
});

test('createCopyGadget mounts the copy gadget through the slot contract', () => {
  const gadget = createCopyGadget({
    getLastResponse: () => 'the last response',
    reportFailure: () => {},
    getClipboard: () => null,
  });
  assert.equal(gadget.id, COPY_GADGET_ID);
  assert.equal(gadget.icon, 'copy');
  assert.ok(gadget.label.length > 0);
  assert.equal(typeof gadget.onPress, 'function');
});

test('the copy gadget press reports an honest failure when the clipboard is unavailable', async () => {
  const failures: string[] = [];
  const gadget = createCopyGadget({
    getLastResponse: () => 'the last response',
    reportFailure: (error) => failures.push(error),
    getClipboard: () => null,
  });
  await gadget.onPress();
  assert.equal(failures.length, 1);
  assert.match(failures[0], /copy gadget/);
});

test('the copy gadget press reports an honest failure when there is no last response', async () => {
  const failures: string[] = [];
  const gadget = createCopyGadget({
    getLastResponse: () => null,
    reportFailure: (error) => failures.push(error),
    getClipboard: () => recordingClipboard([]),
  });
  await gadget.onPress();
  assert.equal(failures.length, 1);
  assert.match(failures[0], /no last response/);
});

test('the copy gadget press copies the last response and reports nothing on success', async () => {
  const written: string[] = [];
  const failures: string[] = [];
  const gadget = createCopyGadget({
    getLastResponse: () => 'the last response',
    reportFailure: (error) => failures.push(error),
    getClipboard: () => recordingClipboard(written),
  });
  await gadget.onPress();
  assert.deepEqual(written, ['the last response']);
  assert.deepEqual(failures, [], 'a successful copy is never reported as a failure');
});