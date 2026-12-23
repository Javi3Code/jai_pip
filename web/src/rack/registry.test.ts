// Unit tests for the pure rack slot registry (PIP-10 T1, S1/S3 frozen contract).
// Asserts the registry through its public API only — no DOM, no React.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  listGadgets,
  pressGadget,
  registerGadget,
  subscribe,
  type GadgetMount,
} from './registry.ts';

/** Build a mount with a no-op press. */
function mount(id: string, onPress: GadgetMount['onPress'] = () => {}): GadgetMount {
  return { id, label: id.toUpperCase(), onPress };
}

test('listGadgets returns gadgets in stable registration order', () => {
  const unregister = [
    registerGadget(mount('a')),
    registerGadget(mount('b')),
    registerGadget(mount('c')),
  ];
  try {
    assert.deepEqual(listGadgets().map((g) => g.id), ['a', 'b', 'c']);
  } finally {
    for (const u of unregister) u();
  }
});

test('the unregister function removes exactly its gadget and is idempotent', () => {
  const unregisterA = registerGadget(mount('a'));
  const unregisterB = registerGadget(mount('b'));
  try {
    unregisterB();
    assert.deepEqual(listGadgets().map((g) => g.id), ['a']);
    // Calling unregister twice must not remove anything else or throw.
    unregisterB();
    assert.deepEqual(listGadgets().map((g) => g.id), ['a']);
    unregisterA();
    assert.deepEqual(listGadgets(), []);
  } finally {
    unregisterA();
  }
});

test('pressGadget dispatches onPress and resolves after it completes', async () => {
  const calls: string[] = [];
  const unregisterSync = registerGadget(
    mount('sync', () => {
      calls.push('sync');
    }),
  );
  const unregisterAsync = registerGadget(
    mount('async', async () => {
      calls.push('async-start');
      await new Promise((resolve) => setTimeout(resolve, 5));
      calls.push('async-end');
    }),
  );
  try {
    await pressGadget('sync');
    assert.deepEqual(calls, ['sync']);
    await pressGadget('async');
    assert.deepEqual(
      calls,
      ['sync', 'async-start', 'async-end'],
      'press must resolve only after onPress completes',
    );
  } finally {
    unregisterSync();
    unregisterAsync();
  }
});

test('pressGadget on an unknown id resolves without throwing', async () => {
  await assert.doesNotReject(pressGadget('no-such-gadget'));
});

test('subscribe is notified on register and unregister; unsubscribe stops notifications', () => {
  let notifications = 0;
  const unsubscribe = subscribe(() => {
    notifications += 1;
  });
  try {
    const unregister = registerGadget(mount('a'));
    assert.equal(notifications, 1, 'register notifies subscribers');
    unregister();
    assert.equal(notifications, 2, 'unregister notifies subscribers');
    // An idempotent second unregister changes nothing and notifies nobody.
    unregister();
    assert.equal(notifications, 2);
    unsubscribe();
    const unregisterB = registerGadget(mount('b'));
    assert.equal(notifications, 2, 'an unsubscribed listener is never notified again');
    unregisterB();
    assert.equal(notifications, 2);
  } finally {
    unsubscribe();
  }
});

test('listGadgets returns a cached snapshot: the same reference until the registry changes', () => {
  // useSyncExternalStore requires a stable snapshot reference between changes.
  const unregister = registerGadget(mount('a'));
  try {
    const before = listGadgets();
    assert.equal(listGadgets(), before, 'an unchanged registry keeps the same snapshot');
    const unregisterB = registerGadget(mount('b'));
    assert.notEqual(listGadgets(), before, 'a registration produces a new snapshot');
    unregisterB();
    assert.notEqual(listGadgets(), before, 'an unregister produces a new snapshot');
  } finally {
    unregister();
  }
});