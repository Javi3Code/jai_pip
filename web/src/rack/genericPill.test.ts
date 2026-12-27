// Unit tests for the pure generic-pill descriptor (web/src/rack/genericPill.ts).
// The descriptor is the pure half of the generic render path in App.tsx: any
// registered gadget whose id has no specialized branch renders through it.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  GENERIC_ICON_FALLBACK,
  genericPillDescriptor,
  resolveGenericIconGlyph,
} from './genericPill.ts';
import type { GadgetMount } from './registry.ts';

/** Build a mount with the given overrides (no-op press). */
function mount(overrides: Partial<GadgetMount> = {}): GadgetMount {
  return { id: 'g', label: 'Gadget', onPress: () => {}, ...overrides };
}

test('resolveGenericIconGlyph maps the known icon names to real glyphs', () => {
  for (const icon of ['speaker', 'wave', 'copy', 'plus', 'sessions', 'palette']) {
    assert.notEqual(
      resolveGenericIconGlyph(icon),
      GENERIC_ICON_FALLBACK,
      `icon ${icon} has a real glyph`,
    );
  }
});

test('an unknown icon string falls back to the generic glyph', () => {
  assert.equal(resolveGenericIconGlyph('some-third-party-icon'), GENERIC_ICON_FALLBACK);
});

test('a missing icon falls back to the generic glyph', () => {
  assert.equal(resolveGenericIconGlyph(undefined), GENERIC_ICON_FALLBACK);
});

test('genericPillDescriptor describes label, glyph and an active gadget', () => {
  const descriptor = genericPillDescriptor(mount({ label: 'Weather', icon: 'nope', active: true }));
  assert.equal(descriptor.label, 'Weather');
  assert.equal(descriptor.glyph, GENERIC_ICON_FALLBACK, 'an unknown icon uses the fallback');
  assert.equal(descriptor.active, true);
  assert.ok(descriptor.ariaLabel.includes('Weather'));
  assert.ok(descriptor.ariaLabel.includes('active'));
});

test('genericPillDescriptor defaults to inactive with the fallback glyph', () => {
  const descriptor = genericPillDescriptor(mount());
  assert.equal(descriptor.active, false);
  assert.equal(descriptor.glyph, GENERIC_ICON_FALLBACK);
  assert.equal(descriptor.ariaLabel, 'Gadget');
});

test('genericPillDescriptor keeps the mount label verbatim', () => {
  const descriptor = genericPillDescriptor(mount({ label: 'Mi gadget' }));
  assert.equal(descriptor.label, 'Mi gadget');
});