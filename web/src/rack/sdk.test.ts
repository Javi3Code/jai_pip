// Unit tests for the public gadget SDK entry point (web/src/rack/index.ts).
// Asserts the SDK surface through its public API only — no DOM, no React.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import * as sdk from './index.ts';

test('the SDK exposes a versioned public surface', () => {
  assert.equal(typeof sdk.SDK_VERSION, 'string');
  assert.match(sdk.SDK_VERSION, /^\d+\.\d+\.\d+$/, 'SDK_VERSION is semver-like');
  assert.equal(typeof sdk.registerGadget, 'function');
  assert.equal(typeof sdk.listGadgets, 'function');
  assert.equal(typeof sdk.pressGadget, 'function');
  assert.equal(typeof sdk.subscribe, 'function');
  assert.equal(typeof sdk.genericPillDescriptor, 'function');
  assert.equal(typeof sdk.resolveGenericIconGlyph, 'function');
  assert.equal(typeof sdk.GENERIC_ICON_FALLBACK, 'string');
});

test('the SDK register/list/press round-trip works through the public entry point', async () => {
  const calls: string[] = [];
  const unregister = sdk.registerGadget({
    id: 'sdk-roundtrip',
    label: 'SDK',
    icon: 'some-third-party-icon',
    onPress: () => {
      calls.push('pressed');
    },
  });
  try {
    assert.ok(
      sdk.listGadgets().some((g) => g.id === 'sdk-roundtrip'),
      'a gadget registered through the SDK is listed',
    );
    await sdk.pressGadget('sdk-roundtrip');
    assert.deepEqual(calls, ['pressed']);
  } finally {
    unregister();
  }
  assert.ok(
    !sdk.listGadgets().some((g) => g.id === 'sdk-roundtrip'),
    'unregister through the SDK removes the gadget',
  );
});

test('the SDK listGadgets is the cached registry snapshot', () => {
  const unregister = sdk.registerGadget({ id: 'sdk-snapshot', label: 'S', onPress: () => {} });
  try {
    assert.equal(
      sdk.listGadgets(),
      sdk.listGadgets(),
      'an unchanged registry keeps the same snapshot reference',
    );
  } finally {
    unregister();
  }
});