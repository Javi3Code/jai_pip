// Unit test for the pure prompt-shell state module.
// Asserts state transitions only — no DOM, no fetch, no three.js.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  canSubmit,
  initialShellState,
  shellReducer,
  type ShellState,
} from './shell.ts';
import { createDeliveryGuard } from '../stt/capture.ts';

/** Helper: apply a sequence of actions and return the final state. */
function apply(state: ShellState, ...actions: Parameters<typeof shellReducer>[1][]): ShellState {
  return actions.reduce(shellReducer, state);
}

test('initial state is closed, empty and idle', () => {
  assert.equal(initialShellState.open, false);
  assert.equal(initialShellState.draft, '');
  assert.equal(initialShellState.status, 'idle');
  assert.equal(initialShellState.response, null);
  assert.equal(initialShellState.error, null);
  assert.equal(initialShellState.exitCode, null);
});

test('toggle opens the shell and toggling again closes it back to rest', () => {
  const opened = apply(initialShellState, { type: 'toggle' });
  assert.equal(opened.open, true);
  assert.equal(opened.status, 'idle');

  const closed = apply(opened, { type: 'toggle' });
  assert.deepEqual(closed, initialShellState, 'closing must return to the rest pose');
});

test('open when already open and close when closed are no-ops', () => {
  const opened = apply(initialShellState, { type: 'open' });
  assert.deepEqual(apply(opened, { type: 'open' }), opened);
  assert.deepEqual(apply(initialShellState, { type: 'close' }), initialShellState);
});

test('close resets an open shell with a draft back to rest', () => {
  const withDraft = apply(initialShellState, { type: 'open' }, { type: 'draft', text: 'hello' });
  assert.equal(withDraft.draft, 'hello');
  assert.deepEqual(apply(withDraft, { type: 'close' }), initialShellState);
});

test('draft updates the text without changing open or lifecycle state', () => {
  const state = apply(initialShellState, { type: 'draft', text: 'fix the build' });
  assert.equal(state.draft, 'fix the build');
  assert.equal(state.open, false);
  assert.equal(state.status, 'idle');
});

test('submit is ignored while closed or with an empty/blank draft', () => {
  // Closed shell: submit must not start a lifecycle.
  assert.deepEqual(
    apply(initialShellState, { type: 'submit' }),
    initialShellState,
  );
  // Open but empty draft: no submission.
  const openEmpty = apply(initialShellState, { type: 'open' });
  assert.deepEqual(apply(openEmpty, { type: 'submit' }), openEmpty);
  const openBlank = apply(openEmpty, { type: 'draft', text: '   ' });
  assert.deepEqual(apply(openBlank, { type: 'submit' }), openBlank);
});

test('submit with text while open moves the lifecycle to submitting', () => {
  const submitting = apply(
    initialShellState,
    { type: 'open' },
    { type: 'draft', text: 'run the loop' },
    { type: 'submit' },
  );
  assert.equal(submitting.open, true);
  assert.equal(submitting.status, 'submitting');
  assert.equal(submitting.draft, 'run the loop', 'draft is kept while submitting');
});

test('submitSuccess only applies from submitting and records the response', () => {
  const submitting = apply(
    initialShellState,
    { type: 'open' },
    { type: 'draft', text: 'hi' },
    { type: 'submit' },
  );
  const done = apply(submitting, {
    type: 'submitSuccess',
    response: 'loop finished',
    exitCode: 0,
  });
  assert.equal(done.status, 'done');
  assert.equal(done.response, 'loop finished');
  assert.equal(done.exitCode, 0);
  assert.equal(done.error, null);
});

test('submitFailure only applies from submitting and records the honest error', () => {
  const submitting = apply(
    initialShellState,
    { type: 'open' },
    { type: 'draft', text: 'hi' },
    { type: 'submit' },
  );
  const failed = apply(submitting, {
    type: 'submitFailure',
    error: 'transport failure: faust resolver missing',
    exitCode: 2,
  });
  assert.equal(failed.status, 'error');
  assert.equal(failed.error, 'transport failure: faust resolver missing');
  assert.equal(failed.exitCode, 2);
  assert.equal(failed.response, null);
});

// S3 — honest offline state: when no pip serve is listening at the
// configured base URL the pet states it plainly. The lifecycle stage is
// `unavailable`, NOT `error`: the error stage (and the mascot's error face)
// belongs to a failure the server really answered with — never to a server
// that never answered at all.

test('serverUnavailable applies from submitting: honest message, draft kept, not an error status', () => {
  const submitting = apply(
    initialShellState,
    { type: 'open' },
    { type: 'draft', text: 'hi' },
    { type: 'submit' },
  );
  const offline = apply(submitting, {
    type: 'serverUnavailable',
    error: 'pip serve is not running at http://127.0.0.1:8798 — start it with `pip serve` (connect ECONNREFUSED)',
  });
  assert.equal(offline.status, 'unavailable');
  assert.notEqual(offline.status, 'error', 'an unanswered server is not an agent failure');
  assert.equal(offline.error?.startsWith('pip serve is not running at http://127.0.0.1:8798'), true);
  assert.equal(offline.draft, 'hi', 'the draft must survive so the user can retry');
  assert.equal(offline.response, null);
  assert.equal(offline.exitCode, null, 'no server answer — no exit code');
});

test('serverUnavailable is ignored outside submitting', () => {
  assert.deepEqual(
    apply(initialShellState, { type: 'serverUnavailable', error: 'late' }),
    initialShellState,
  );
  const done = apply(
    initialShellState,
    { type: 'open' },
    { type: 'draft', text: 'hi' },
    { type: 'submit' },
    { type: 'submitSuccess', response: 'ok', exitCode: 0 },
  );
  assert.deepEqual(
    apply(done, { type: 'serverUnavailable', error: 'late' }),
    done,
  );
});

test('a submit from unavailable restarts the lifecycle and clears the message', () => {
  const unavailable = apply(
    initialShellState,
    { type: 'open' },
    { type: 'draft', text: 'hi' },
    { type: 'submit' },
    { type: 'serverUnavailable', error: 'pip serve is not running at http://127.0.0.1:8798' },
  );
  assert.equal(canSubmit(unavailable), true, 'the user can retry without retyping');
  const retry = apply(unavailable, { type: 'submit' });
  assert.equal(retry.status, 'submitting');
  assert.equal(retry.error, null, 'the honest message clears on the next attempt');
  assert.equal(retry.draft, 'hi');
});

test('a success or failure outside submitting never fakes a result', () => {
  // Idle shell: a stray success must not render as a response.
  assert.deepEqual(
    apply(initialShellState, { type: 'submitSuccess', response: 'x', exitCode: 0 }),
    initialShellState,
  );
  assert.deepEqual(
    apply(initialShellState, { type: 'submitFailure', error: 'x', exitCode: 2 }),
    initialShellState,
  );
  // Done shell: a second result cannot overwrite the first.
  const done = apply(
    initialShellState,
    { type: 'open' },
    { type: 'draft', text: 'hi' },
    { type: 'submit' },
    { type: 'submitSuccess', response: 'ok', exitCode: 0 },
  );
  assert.deepEqual(
    apply(done, { type: 'submitFailure', error: 'late', exitCode: 2 }),
    done,
  );
});

test('closing mid-flight discards the lifecycle; a late result is ignored', () => {
  const submitting = apply(
    initialShellState,
    { type: 'open' },
    { type: 'draft', text: 'hi' },
    { type: 'submit' },
  );
  const closed = apply(submitting, { type: 'close' });
  assert.deepEqual(closed, initialShellState);
  assert.deepEqual(
    apply(closed, { type: 'submitSuccess', response: 'late', exitCode: 0 }),
    initialShellState,
  );
});

test('sttDelivered opens the shell with the transcript as the draft', () => {
  const delivered = apply(initialShellState, { type: 'sttDelivered', text: 'open the loop' });
  assert.equal(delivered.open, true);
  assert.equal(delivered.draft, 'open the loop');
  assert.equal(delivered.status, 'idle');
  assert.equal(delivered.response, null);
  assert.equal(delivered.error, null);
});

test('an empty transcript still opens the shell with an empty draft', () => {
  // The bridge stays honest: an empty capture is a success; the shell decides
  // what an empty capture means.
  const delivered = apply(initialShellState, { type: 'sttDelivered', text: '' });
  assert.equal(delivered.open, true);
  assert.equal(delivered.draft, '');
  assert.equal(delivered.status, 'idle');
  // An empty draft is never submittable.
  assert.equal(canSubmit(delivered), false);
});

test('sttDelivered resets a previous lifecycle and replaces the draft', () => {
  const done = apply(
    initialShellState,
    { type: 'open' },
    { type: 'draft', text: 'old' },
    { type: 'submit' },
    { type: 'submitSuccess', response: 'old response', exitCode: 0 },
  );
  const delivered = apply(done, { type: 'sttDelivered', text: 'new capture' });
  assert.equal(delivered.open, true);
  assert.equal(delivered.draft, 'new capture');
  assert.equal(delivered.status, 'idle');
  assert.equal(delivered.response, null);
});

test('sttFailed opens the shell with the honest error message', () => {
  const failed = apply(initialShellState, {
    type: 'sttFailed',
    error: 'stt upstream failure: connection refused',
    exitCode: 2,
  });
  assert.equal(failed.open, true);
  assert.equal(failed.status, 'error');
  assert.equal(failed.error, 'stt upstream failure: connection refused');
  assert.equal(failed.exitCode, 2);
  assert.equal(failed.draft, '');
});

test('closing the shell after an STT failure returns to rest', () => {
  const failed = apply(initialShellState, {
    type: 'sttFailed',
    error: 'mic denied',
    exitCode: 2,
  });
  assert.deepEqual(apply(failed, { type: 'close' }), initialShellState);
});

test('closing during an in-flight STT delivery ignores the late result: the shell stays closed at rest', () => {
  // A capture chain is in flight: the delivery stamped its token.
  const guard = createDeliveryGuard();
  const token = guard.start();
  assert.equal(guard.isCurrent(token), true);

  // The user closes the shell while the delivery is in flight: the close
  // invalidates the in-flight delivery.
  const open = apply(initialShellState, { type: 'open' }, { type: 'draft', text: 'hi' });
  const closed = apply(open, { type: 'close' });
  assert.deepEqual(closed, initialShellState);
  guard.invalidate();

  // The late success/failure resolves after close and is ignored — the App
  // never dispatches sttDelivered/sttFailed, so the shell stays closed.
  assert.equal(guard.isCurrent(token), false, 'a late result must not be dispatched');
  assert.deepEqual(closed, initialShellState, 'the shell must stay closed at rest');

  // A new capture starts a fresh delivery; the old token stays stale.
  const next = guard.start();
  assert.equal(guard.isCurrent(next), true);
  assert.equal(guard.isCurrent(token), false);
});

test('initial state carries no speech error', () => {
  assert.equal(initialShellState.speechError, null);
});

test('ttsFailed records the honest speech error while the response still renders', () => {
  const done = apply(
    initialShellState,
    { type: 'open' },
    { type: 'draft', text: 'hi' },
    { type: 'submit' },
    { type: 'submitSuccess', response: 'hello there', exitCode: 0 },
  );
  const failed = apply(done, {
    type: 'ttsFailed',
    error: 'tts synthesis failure: upstream unreachable',
  });
  assert.equal(failed.status, 'done');
  assert.equal(failed.response, 'hello there', 'speech failure never gates the text');
  assert.equal(failed.speechError, 'tts synthesis failure: upstream unreachable');
});

test('ttsFailed is ignored outside an open shell with a rendered response', () => {
  // Closed shell: a late speech failure must not reopen anything.
  assert.deepEqual(
    apply(initialShellState, { type: 'ttsFailed', error: 'late' }),
    initialShellState,
  );
  // Still submitting: the response has not rendered yet.
  const submitting = apply(
    initialShellState,
    { type: 'open' },
    { type: 'draft', text: 'hi' },
    { type: 'submit' },
  );
  assert.deepEqual(
    apply(submitting, { type: 'ttsFailed', error: 'x' }),
    submitting,
  );
});

test('a new submit clears a previous speech error', () => {
  const done = apply(
    initialShellState,
    { type: 'open' },
    { type: 'draft', text: 'hi' },
    { type: 'submit' },
    { type: 'submitSuccess', response: 'ok', exitCode: 0 },
    { type: 'ttsFailed', error: 'tts down' },
  );
  const again = apply(done, { type: 'draft', text: 'next' }, { type: 'submit' });
  assert.equal(again.speechError, null);
});

test('closing the shell after a speech failure returns to rest', () => {
  const done = apply(
    initialShellState,
    { type: 'open' },
    { type: 'draft', text: 'hi' },
    { type: 'submit' },
    { type: 'submitSuccess', response: 'ok', exitCode: 0 },
    { type: 'ttsFailed', error: 'tts down' },
  );
  assert.deepEqual(apply(done, { type: 'close' }), initialShellState);
});

test('initial state carries no gadget error', () => {
  assert.equal(initialShellState.gadgetError, null);
});

test('gadgetFailed records the honest error while the shell stays open and the response still renders', () => {
  const done = apply(
    initialShellState,
    { type: 'open' },
    { type: 'draft', text: 'hi' },
    { type: 'submit' },
    { type: 'submitSuccess', response: 'hello there', exitCode: 0 },
  );
  const failed = apply(done, {
    type: 'gadgetFailed',
    error: 'copy gadget: clipboard unavailable',
  });
  assert.equal(failed.open, true);
  assert.equal(failed.status, 'done');
  assert.equal(failed.response, 'hello there', 'a gadget failure never gates the response');
  assert.equal(failed.gadgetError, 'copy gadget: clipboard unavailable');
});

test('gadgetFailed is ignored while the shell is closed', () => {
  // A late gadget failure must never reopen or fake anything.
  assert.deepEqual(
    apply(initialShellState, { type: 'gadgetFailed', error: 'copy gadget: clipboard unavailable' }),
    initialShellState,
  );
  // Still submitting: the failure is recorded only while open.
  const submitting = apply(
    initialShellState,
    { type: 'open' },
    { type: 'draft', text: 'hi' },
    { type: 'submit' },
  );
  const failed = apply(submitting, { type: 'gadgetFailed', error: 'x' });
  assert.equal(failed.open, true);
  assert.equal(failed.gadgetError, 'x');
});

test('a new submit clears a previous gadget error', () => {
  const done = apply(
    initialShellState,
    { type: 'open' },
    { type: 'draft', text: 'hi' },
    { type: 'submit' },
    { type: 'submitSuccess', response: 'ok', exitCode: 0 },
    { type: 'gadgetFailed', error: 'copy gadget: clipboard unavailable' },
  );
  const again = apply(done, { type: 'draft', text: 'next' }, { type: 'submit' });
  assert.equal(again.gadgetError, null);
});

test('closing the shell after a gadget failure returns to rest', () => {
  const done = apply(
    initialShellState,
    { type: 'open' },
    { type: 'draft', text: 'hi' },
    { type: 'submit' },
    { type: 'submitSuccess', response: 'ok', exitCode: 0 },
    { type: 'gadgetFailed', error: 'copy gadget: clipboard unavailable' },
  );
  assert.equal(done.gadgetError, 'copy gadget: clipboard unavailable');
  assert.deepEqual(apply(done, { type: 'close' }), initialShellState);
});

// S4: the rack-status flow the probe pins — a gadget press while a submit
// is in flight records the honest failure, and the server's success keeps
// it (only a NEW submit clears it), so the failure surfaces at the rack
// alongside the response instead of being lost.
test('gadgetFailed applies while a submit is in flight and survives its success', () => {
  const submitting = apply(
    initialShellState,
    { type: 'open' },
    { type: 'draft', text: 'hi' },
    { type: 'submit' },
  );
  const failed = apply(submitting, {
    type: 'gadgetFailed',
    error: 'skins gadget: no other skins unlocked yet',
  });
  assert.equal(failed.gadgetError, 'skins gadget: no other skins unlocked yet');
  const done = apply(failed, { type: 'submitSuccess', response: 'ok', exitCode: 0 });
  assert.equal(done.status, 'done');
  assert.equal(done.gadgetError, 'skins gadget: no other skins unlocked yet',
    'a successful answer never hides a gadget failure');
});

test('reopening after a completed run starts fresh', () => {
  const done = apply(
    initialShellState,
    { type: 'open' },
    { type: 'draft', text: 'hi' },
    { type: 'submit' },
    { type: 'submitSuccess', response: 'ok', exitCode: 0 },
  );
  const reopened = apply(done, { type: 'toggle' }, { type: 'toggle' }, { type: 'open' });
  assert.equal(reopened.open, true);
  assert.equal(reopened.status, 'idle');
  assert.equal(reopened.response, null);
  assert.equal(reopened.error, null);
  assert.equal(reopened.draft, '');
});

// E1-e: the voice send command — the spoken "enviar" sends the panel's
// content instead of just landing the transcript.
test('voiceSend opens the panel with the prompt and starts the submit lifecycle', () => {
  const sent = apply(initialShellState, { type: 'voiceSend', text: 'fix the build' });
  assert.equal(sent.open, true);
  assert.equal(sent.draft, 'fix the build');
  assert.equal(sent.status, 'submitting');
  assert.equal(sent.response, null);
  assert.equal(sent.error, null);
});

test('voiceSend resets a previous lifecycle (response/error cleared)', () => {
  const done = apply(
    initialShellState,
    { type: 'open' },
    { type: 'draft', text: 'old' },
    { type: 'submit' },
    { type: 'submitSuccess', response: 'old response', exitCode: 0 },
  );
  const sent = apply(done, { type: 'voiceSend', text: 'new' });
  assert.equal(sent.status, 'submitting');
  assert.equal(sent.response, null);
  assert.equal(sent.draft, 'new');
});

test('voiceSend is ignored while a submit is in flight — never a double send', () => {
  const submitting = apply(
    initialShellState,
    { type: 'open' },
    { type: 'draft', text: 'x' },
    { type: 'submit' },
  );
  assert.deepEqual(apply(submitting, { type: 'voiceSend', text: 'y' }), submitting);
});

test('the voiceSend lifecycle settles honestly (submitSuccess applies)', () => {
  const sent = apply(initialShellState, { type: 'voiceSend', text: 'x' });
  const done = apply(sent, { type: 'submitSuccess', response: 'ok', exitCode: 0 });
  assert.equal(done.status, 'done');
  assert.equal(done.response, 'ok');
});
