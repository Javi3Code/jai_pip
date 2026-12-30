// Unit tests for the Electron pet-window resize controller (S2): the
// main-process side of the "zampa" stepped shrink/restore. Pure CommonJS
// module (no electron import) shared with electron/main.cjs so the same
// validated payloads and bounds math are pinned here.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const resize = require('../../electron/petResize.cjs') as {
  validateResizePayload: (payload: unknown) =>
    | { ok: true; value: { phase: 'begin' | 'step' | 'end'; scale: number; anchor: { x: number; y: number } } }
    | { ok: false; error: string };
  createResizeController: (options: {
    getBounds: () => { x: number; y: number; width: number; height: number };
    setBounds: (bounds: { x: number; y: number; width: number; height: number }) => void;
  }) => {
    handle: (payload: unknown) => { ok: true; bounds: { x: number; y: number; width: number; height: number } } | { ok: false; error: string };
    isActive: () => boolean;
  };
  MIN_SCALE: number;
  MAX_SCALE: number;
};

function fakeWindow(initial: { x: number; y: number; width: number; height: number }) {
  let bounds = { ...initial };
  return {
    peek: () => ({ ...bounds }),
    externallyMove: (next: Partial<typeof initial>) => {
      bounds = { ...bounds, ...next };
    },
    controller: resize.createResizeController({
      getBounds: () => bounds,
      setBounds: (b) => {
        bounds = { ...b };
      },
    }),
  };
}

test('validateResizePayload accepts the three phases with validated fields', () => {
  assert.deepEqual(resize.validateResizePayload({ phase: 'begin' }), {
    ok: true,
    value: { phase: 'begin', scale: 1, anchor: { x: 0.5, y: 0.5 } },
  });
  const begin = resize.validateResizePayload({ phase: 'begin', anchor: { x: 0.25, y: 0.4 } });
  assert.equal(begin.ok, true);
  if (begin.ok) assert.deepEqual(begin.value.anchor, { x: 0.25, y: 0.4 });
  const step = resize.validateResizePayload({ phase: 'step', scale: 0.5 });
  assert.equal(step.ok, true);
  if (step.ok) assert.equal(step.value.scale, 0.5);
  assert.equal(resize.validateResizePayload({ phase: 'end' }).ok, true);
});

test('validateResizePayload rejects malformed payloads honestly', () => {
  const bad: unknown[] = [
    null,
    undefined,
    'step',
    42,
    [],
    {},
    { phase: 'nope' },
    { phase: 'step' },
    { phase: 'step', scale: '0.5' },
    { phase: 'step', scale: Number.NaN },
    { phase: 'step', scale: Number.POSITIVE_INFINITY },
    { phase: 'step', scale: 0.05 },
    { phase: 'step', scale: 1.5 },
    { phase: 'begin', anchor: 'left' },
    { phase: 'begin', anchor: { x: -0.1, y: 0.5 } },
    { phase: 'begin', anchor: { x: 0.5, y: 1.2 } },
    { phase: 'begin', anchor: { x: 0.5, y: Number.NaN } },
    { phase: 'end', scale: 2 },
  ];
  for (const payload of bad) {
    const result = resize.validateResizePayload(payload);
    assert.equal(result.ok, false, `payload must be rejected: ${JSON.stringify(payload)}`);
    if (!result.ok) assert.ok(result.error.length > 0, 'rejection names its cause');
  }
});

test('begin + steps shrink the window around the mouth anchor; end restores it', () => {
  const win = fakeWindow({ x: 1000, y: 600, width: 520, height: 480 });
  const anchor = { x: 0.22, y: 0.4 };
  const anchorX = 1000 + 520 * anchor.x;
  const anchorY = 600 + 480 * anchor.y;

  assert.equal(win.controller.isActive(), false);
  const begun = win.controller.handle({ phase: 'begin', anchor });
  assert.equal(begun.ok, true);
  assert.equal(win.controller.isActive(), true);
  assert.deepEqual(win.peek(), { x: 1000, y: 600, width: 520, height: 480 });

  const mid = win.controller.handle({ phase: 'step', scale: 0.5 });
  assert.equal(mid.ok, true);
  const b = win.peek();
  assert.ok(Math.abs(b.width - 260) <= 1, `width ${b.width}`);
  assert.ok(Math.abs(b.height - 240) <= 1, `height ${b.height}`);
  // The mouth anchor stays put on the desktop while the window shrinks.
  assert.ok(Math.abs(b.x + b.width * anchor.x - anchorX) <= 1.5, 'anchor x moved');
  assert.ok(Math.abs(b.y + b.height * anchor.y - anchorY) <= 1.5, 'anchor y moved');

  const restored = win.controller.handle({ phase: 'end' });
  assert.equal(restored.ok, true);
  assert.deepEqual(win.peek(), { x: 1000, y: 600, width: 520, height: 480 });
  assert.equal(win.controller.isActive(), false);
});

test('a second effect while one is active is refused', () => {
  const win = fakeWindow({ x: 0, y: 0, width: 520, height: 480 });
  assert.equal(win.controller.handle({ phase: 'begin' }).ok, true);
  const second = win.controller.handle({ phase: 'begin' });
  assert.equal(second.ok, false);
  if (!second.ok) assert.match(second.error, /active/i);
  assert.equal(win.controller.handle({ phase: 'step', scale: 0.8 }).ok, true);
});

test('step and end before begin are refused', () => {
  const win = fakeWindow({ x: 0, y: 0, width: 520, height: 480 });
  assert.equal(win.controller.handle({ phase: 'step', scale: 0.5 }).ok, false);
  assert.equal(win.controller.handle({ phase: 'end' }).ok, false);
  assert.deepEqual(win.peek(), { x: 0, y: 0, width: 520, height: 480 });
});

test('never fights a user move: an external move mid-effect is adopted', () => {
  const win = fakeWindow({ x: 1000, y: 600, width: 520, height: 480 });
  assert.equal(win.controller.handle({ phase: 'begin', anchor: { x: 0.5, y: 0.5 } }).ok, true);
  assert.equal(win.controller.handle({ phase: 'step', scale: 0.8 }).ok, true);
  // The user drags the (now smaller) window somewhere else.
  const dragged = win.peek();
  win.externallyMove({ x: dragged.x + 300, y: dragged.y - 150 });
  const moved = win.peek();
  const step = win.controller.handle({ phase: 'step', scale: 0.6 });
  assert.equal(step.ok, true);
  const b = win.peek();
  assert.ok(Math.abs(b.width - 312) <= 1, 'step still follows the requested scale');
  assert.ok(b.x > moved.x - 1, 'the window does not snap back to the pre-drag position');
  assert.ok(Math.abs(b.x + b.width * 0.5 - (moved.x + moved.width * 0.5)) <= 1.5, 'anchor follows the moved window');
  const end = win.controller.handle({ phase: 'end' });
  assert.equal(end.ok, true);
  const final = win.peek();
  assert.equal(final.width, 520, 'restores the original size around the moved anchor');
  assert.equal(final.height, 480);
  // The mouth anchor the user dragged stays where they left it.
  assert.ok(Math.abs(final.x + final.width * 0.5 - (moved.x + moved.width * 0.5)) <= 1.5,
    'restore keeps the moved anchor position');
  assert.ok(Math.abs(final.y + final.height * 0.5 - (moved.y + moved.height * 0.5)) <= 1.5);
});

test('never fights a user resize: an external size change becomes the restore target', () => {
  const win = fakeWindow({ x: 100, y: 100, width: 520, height: 480 });
  assert.equal(win.controller.handle({ phase: 'begin', anchor: { x: 0.5, y: 0.5 } }).ok, true);
  assert.equal(win.controller.handle({ phase: 'step', scale: 0.7 }).ok, true);
  win.externallyMove({ width: 600, height: 500 });
  assert.equal(win.controller.handle({ phase: 'step', scale: 0.5 }).ok, true);
  const b = win.peek();
  assert.ok(Math.abs(b.width - 300) <= 1, `width follows the new base (${b.width})`);
  assert.ok(Math.abs(b.height - 250) <= 1, `height follows the new base (${b.height})`);
  assert.equal(win.controller.handle({ phase: 'end' }).ok, true);
  const final = win.peek();
  assert.equal(final.width, 600, 'the user resize is not overwritten');
  assert.equal(final.height, 500);
});

test('invalid payloads through the controller are refused without changing bounds', () => {
  const win = fakeWindow({ x: 10, y: 20, width: 520, height: 480 });
  const before = win.peek();
  for (const payload of [null, { phase: 'step', scale: 9 }, { phase: 'begin', anchor: { x: 2, y: 0 } }]) {
    assert.equal(win.controller.handle(payload).ok, false);
  }
  assert.deepEqual(win.peek(), before);
  assert.equal(win.controller.isActive(), false);
});

test('scale bounds clamp into the declared range', () => {
  const win = fakeWindow({ x: 0, y: 0, width: 520, height: 480 });
  assert.equal(win.controller.handle({ phase: 'begin' }).ok, true);
  assert.equal(win.controller.handle({ phase: 'step', scale: resize.MIN_SCALE }).ok, true);
  const b = win.peek();
  assert.ok(Math.abs(b.width - 520 * resize.MIN_SCALE) <= 1);
  assert.ok(resize.MAX_SCALE === 1);
  assert.equal(win.controller.handle({ phase: 'end' }).ok, true);
  assert.deepEqual(win.peek(), { x: 0, y: 0, width: 520, height: 480 });
});
