// Unit tests for the typed step ledger (wave 6, odd/tasks/pip-flow-cards.md
// S2): states are honest (pending, running, verified, denied, failed) and an
// unexecuted step is never shown as a pass.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  STEP_STATES,
  currentStep,
  parseSessionSteps,
  sessionStepsFor,
  stepStateLabel,
} from './steps.ts';

test('parseSessionSteps is undefined when the additive field is absent or malformed', () => {
  for (const bad of [undefined, null, 'steps', 42, { steps: [] }]) {
    assert.equal(
      parseSessionSteps(bad),
      undefined,
      `steps ${JSON.stringify(bad)} must not fabricate a list`,
    );
  }
});

test('parseSessionSteps keeps all five real states in order', () => {
  assert.deepEqual(STEP_STATES, ['pending', 'running', 'verified', 'denied', 'failed']);
  const parsed = parseSessionSteps(
    STEP_STATES.map((state, i) => ({ index: i + 1, command: `cmd ${i + 1}`, state })),
  );
  assert.deepEqual(parsed, [
    { index: 1, command: 'cmd 1', state: 'pending' },
    { index: 2, command: 'cmd 2', state: 'running' },
    { index: 3, command: 'cmd 3', state: 'verified' },
    { index: 4, command: 'cmd 4', state: 'denied' },
    { index: 5, command: 'cmd 5', state: 'failed' },
  ]);
});

test('parseSessionSteps drops malformed entries and unknown states', () => {
  const parsed = parseSessionSteps([
    { index: 1, command: 'go test ./...', state: 'verified' },
    { index: 'two', command: 'x', state: 'pending' },
    { index: 3, command: 42, state: 'pending' },
    { index: 4, command: 'y', state: 'passed' },
    null,
  ]);
  assert.deepEqual(parsed, [{ index: 1, command: 'go test ./...', state: 'verified' }]);
});

test('sessionStepsFor returns the active session steps and nothing for other sessions', () => {
  const sessions = [
    { id: 'sess-a', steps: [{ index: 1, command: 'a', state: 'verified' as const }] },
    { id: 'sess-b', steps: [{ index: 1, command: 'b', state: 'pending' as const }] },
    { id: 'sess-c' },
  ];
  assert.deepEqual(sessionStepsFor(sessions, 'sess-b'), [{ index: 1, command: 'b', state: 'pending' }]);
  assert.deepEqual(sessionStepsFor(sessions, 'sess-c'), []);
  assert.deepEqual(sessionStepsFor(sessions, null), []);
  assert.deepEqual(sessionStepsFor(sessions, 'missing'), []);
});

test('currentStep prefers the running step, else the next pending step, never a fake pass', () => {
  const running = currentStep([
    { index: 1, command: 'a', state: 'verified' },
    { index: 2, command: 'b', state: 'running' },
    { index: 3, command: 'c', state: 'pending' },
  ]);
  assert.deepEqual(running, { index: 2, command: 'b', state: 'running' });

  const pending = currentStep([
    { index: 1, command: 'a', state: 'verified' },
    { index: 2, command: 'b', state: 'pending' },
  ]);
  assert.deepEqual(pending, { index: 2, command: 'b', state: 'pending' });

  const allVerified = currentStep([
    { index: 1, command: 'a', state: 'verified' },
    { index: 2, command: 'b', state: 'verified' },
  ]);
  assert.deepEqual(allVerified, { index: 2, command: 'b', state: 'verified' });

  const denied = currentStep([
    { index: 1, command: 'a', state: 'verified' },
    { index: 2, command: 'b', state: 'denied' },
  ]);
  assert.deepEqual(denied, { index: 2, command: 'b', state: 'denied' });

  assert.equal(currentStep([]), null);
});

test('stepStateLabel keeps the server vocabulary honest', () => {
  assert.equal(stepStateLabel('pending'), 'pending');
  assert.equal(stepStateLabel('running'), 'running');
  assert.equal(stepStateLabel('verified'), 'verified');
  assert.equal(stepStateLabel('denied'), 'denied');
  assert.equal(stepStateLabel('failed'), 'failed');
});
