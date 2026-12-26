// Unit tests for the session rack gadgets (B3/B4): the new-session "+" and
// the active-sessions icon. The pure parts are tested here; the DOM wiring
// in App.tsx is thin and untested by design (same split as the copy gadget).
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  NEW_SESSION_GADGET_ID,
  SESSIONS_GADGET_ID,
  createNewSessionGadget,
  createSessionsGadget,
  resolveNewSession,
} from './sessions.ts';

test('resolveNewSession adopts a valid minted id', () => {
  assert.deepEqual(resolveNewSession(() => 'fresh-session'), { ok: true, id: 'fresh-session' });
});

test('resolveNewSession rejects an invalid minted id honestly', () => {
  for (const bad of ['', '.', '..', 'a/b', 'a\\b']) {
    const outcome = resolveNewSession(() => bad);
    assert.equal(outcome.ok, false, `invalid id ${JSON.stringify(bad)} must never be adopted`);
    if (outcome.ok) continue;
    assert.match(outcome.error, /new session/, 'the failing component is named');
  }
});

test('resolveNewSession reports a throwing minter honestly', () => {
  const outcome = resolveNewSession(() => {
    throw new Error('crypto unavailable');
  });
  assert.equal(outcome.ok, false);
  if (outcome.ok) return;
  assert.match(outcome.error, /new session/);
  assert.match(outcome.error, /crypto unavailable/, 'the underlying detail is kept');
});

test('the new-session gadget press adopts the minted id', async () => {
  const adopted: string[] = [];
  const failures: string[] = [];
  const gadget = createNewSessionGadget({
    mintId: () => 'minted-id',
    adopt: (id) => adopted.push(id),
    reportFailure: (error) => failures.push(error),
  });
  assert.equal(gadget.id, NEW_SESSION_GADGET_ID);
  await gadget.onPress();
  assert.deepEqual(adopted, ['minted-id']);
  assert.deepEqual(failures, []);
});

test('the new-session gadget press never adopts an invalid id and reports honestly', async () => {
  const adopted: string[] = [];
  const failures: string[] = [];
  const gadget = createNewSessionGadget({
    mintId: () => 'bad/id',
    adopt: (id) => adopted.push(id),
    reportFailure: (error) => failures.push(error),
  });
  await gadget.onPress();
  assert.deepEqual(adopted, [], 'an invalid id is never adopted');
  assert.equal(failures.length, 1);
  assert.match(failures[0], /new session/);
});

test('the sessions gadget press opens the selector', async () => {
  const opened: number[] = [];
  const failures: string[] = [];
  const gadget = createSessionsGadget({
    openSelector: () => opened.push(1),
    reportFailure: (error) => failures.push(error),
  });
  assert.equal(gadget.id, SESSIONS_GADGET_ID);
  await gadget.onPress();
  assert.equal(opened.length, 1);
  assert.deepEqual(failures, []);
});

test('the sessions gadget press reports a throwing opener honestly', async () => {
  const failures: string[] = [];
  const gadget = createSessionsGadget({
    openSelector: () => {
      throw new Error('selector exploded');
    },
    reportFailure: (error) => failures.push(error),
  });
  await gadget.onPress();
  assert.equal(failures.length, 1);
  assert.match(failures[0], /sessions gadget/);
  assert.match(failures[0], /selector exploded/);
});