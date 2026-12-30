// Unit tests for the state-bound presence snapshot (wave 6,
// odd/tasks/pip-flow-cards.md S3): the ledger head states the mascot state,
// the active provider and model and the current step from real state —
// never a decorative label.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { derivePresence } from './presence.ts';

test('derivePresence binds the mascot state, provider, active model and current step', () => {
  assert.deepEqual(
    derivePresence({
      mascotState: 'focused',
      provider: 'jai_inference',
      activeModel: 'qwen4',
      steps: [
        { index: 1, command: 'go test ./...', state: 'verified' },
        { index: 2, command: 'npm run build', state: 'running' },
        { index: 3, command: 'git status', state: 'pending' },
      ],
    }),
    {
      state: 'focused',
      provider: 'jai_inference',
      model: 'qwen4',
      step: '#2 npm run build · running',
      stepState: 'running',
    },
  );
});

test('derivePresence keeps honest fallbacks — unknown provider, default model, no steps', () => {
  assert.deepEqual(
    derivePresence({ mascotState: 'rest', provider: undefined, activeModel: '', steps: [] }),
    {
      state: 'rest',
      provider: 'unknown',
      model: 'default',
      step: 'no steps',
      stepState: null,
    },
  );
  assert.deepEqual(
    derivePresence({ mascotState: 'rest', provider: '   ', activeModel: '   ', steps: [] }),
    {
      state: 'rest',
      provider: 'unknown',
      model: 'default',
      step: 'no steps',
      stepState: null,
    },
  );
});

test('derivePresence never turns a pending step into a verified pass', () => {
  const snapshot = derivePresence({
    mascotState: 'focused',
    provider: 'jai_inference',
    activeModel: 'qwen4',
    steps: [
      { index: 1, command: 'go test ./...', state: 'verified' },
      { index: 2, command: 'npm run build', state: 'pending' },
    ],
  });
  assert.equal(snapshot.step, '#2 npm run build · pending');
  assert.equal(snapshot.stepState, 'pending');
});

test('derivePresence reports a denied or failed current step honestly', () => {
  const denied = derivePresence({
    mascotState: 'error',
    provider: 'jai_inference',
    activeModel: 'qwen4',
    steps: [
      { index: 1, command: 'curl evil', state: 'denied' },
      { index: 2, command: 'git status', state: 'pending' },
    ],
  });
  assert.equal(denied.stepState, 'pending', 'a denied step is not relabelled into a pass');
  assert.match(denied.step, /pending/);

  const failed = derivePresence({
    mascotState: 'error',
    provider: 'jai_inference',
    activeModel: 'qwen4',
    steps: [{ index: 1, command: 'npm run build', state: 'failed' }],
  });
  assert.equal(failed.step, '#1 npm run build · failed');
  assert.equal(failed.stepState, 'failed');
});
