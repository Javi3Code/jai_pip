// Unit tests for the pure pointer-to-NDC helper.
// The canvas is shifted by a CSS translate in the desktop pet window
// (web/src/App.tsx, --pip-shift-x/y), so client coordinates map to the scene
// through the canvas's own bounding rect, never the window viewport.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { pointerNdc } from './pointer.ts';

/** The measured pet-window canvas rect at 520x480 (translate(-144.1, -60.5)). */
const DOCKED = { left: -144.1, top: -60.5, width: 520, height: 480 };

test('undeformed canvas rect: the viewport centre is NDC origin and corners clamp to ±1', () => {
  const rect = { left: 0, top: 0, width: 1280, height: 800 };
  assert.deepEqual(pointerNdc(640, 400, rect), { x: 0, y: 0 });
  assert.deepEqual(pointerNdc(0, 0, rect), { x: -1, y: 1 });
  assert.deepEqual(pointerNdc(1280, 800, rect), { x: 1, y: -1 });
});

test('shifted canvas: a point over the docked orb centre maps to the scene centre', () => {
  // The docked orb centre in window px: viewport centre + the canvas shift.
  const orb = { x: 520 / 2 + DOCKED.left, y: 480 / 2 + DOCKED.top };
  const ndc = pointerNdc(orb.x, orb.y, DOCKED);
  assert.ok(Math.abs(ndc.x) < 1e-9, `docked orb centre must be NDC x=0, got ${ndc.x}`);
  assert.ok(Math.abs(ndc.y) < 1e-9, `docked orb centre must be NDC y=0, got ${ndc.y}`);
});

test('shifted canvas: the canvas corners map to the NDC corners, not the window corners', () => {
  const topLeft = pointerNdc(DOCKED.left, DOCKED.top, DOCKED);
  assert.ok(Math.abs(topLeft.x + 1) < 1e-9 && Math.abs(topLeft.y - 1) < 1e-9, JSON.stringify(topLeft));
  const bottomRight = pointerNdc(DOCKED.left + DOCKED.width, DOCKED.top + DOCKED.height, DOCKED);
  assert.ok(Math.abs(bottomRight.x - 1) < 1e-9 && Math.abs(bottomRight.y + 1) < 1e-9, JSON.stringify(bottomRight));
});

test('y is inverted: screen y grows down, NDC y grows up', () => {
  const rect = { left: 0, top: 0, width: 200, height: 100 };
  const upper = pointerNdc(100, 25, rect);
  const lower = pointerNdc(100, 75, rect);
  assert.ok(upper.y > 0 && lower.y < 0 && Math.abs(upper.y + lower.y) < 1e-9, `${upper.y} / ${lower.y}`);
});

test('a degenerate (zero-size) rect stays finite instead of dividing by zero', () => {
  const ndc = pointerNdc(10, 20, { left: 0, top: 0, width: 0, height: 0 });
  assert.ok(Number.isFinite(ndc.x) && Number.isFinite(ndc.y), JSON.stringify(ndc));
});
