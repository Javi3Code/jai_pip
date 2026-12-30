// Framing containment invariant for the "zampa" eating effect (S2 review
// follow-up): the pet window shrinks anchored on the ball itself, so the
// mascot's clear box (form + margin) stays INSIDE the window bounds at every
// step of the shrink, the swallow and the restore — the ball may grow
// relative to the frame, but it is never clipped by a window edge — and the
// restore returns to the exact pre-effect size and position.
//
// Pure test: uses the real pet surface layout solve, the real zampa state
// machine and the real resize controller (electron/petResize.cjs). No DOM.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createRequire } from 'node:module';

import { ZAMPA } from '../mascot/contract.ts';
import {
  createZampaState,
  startZampa,
  stepZampa,
  zampaBallCentre,
  zampaBallShift,
  zampaPose,
  type ZampaState,
} from '../mascot/zampa.ts';
import { surfaceLayout } from './layout.ts';

const require = createRequire(import.meta.url);
const resize = require('../../electron/petResize.cjs') as {
  createResizeController: (options: {
    getBounds: () => { x: number; y: number; width: number; height: number };
    setBounds: (bounds: { x: number; y: number; width: number; height: number }) => void;
  }) => {
    handle: (payload: unknown) =>
      | { ok: true; bounds: { x: number; y: number; width: number; height: number } }
      | { ok: false; error: string };
  };
};

const PET_VIEWPORT = { width: 520, height: 480 };
const PET_LAYOUT = surfaceLayout({
  viewport: PET_VIEWPORT,
  desktopPet: true,
  panel: { width: 164, height: 134 },
});
const CLEAR = PET_LAYOUT.formClearBox;

const DT = 1 / 60;

function fakeWindow(initial: { x: number; y: number; width: number; height: number }) {
  let bounds = { ...initial };
  const controller = resize.createResizeController({
    getBounds: () => bounds,
    setBounds: (b) => {
      bounds = { ...b };
    },
  });
  return { controller, peek: () => ({ ...bounds }) };
}

/**
 * Margins between the ball's clear box and the window, in window-local
 * pixels: the stage is pinned to the base viewport inside the shrinking
 * window and translated by the ball shift, so the clear box sits at
 * (clear + shift) relative to the window's own top-left corner.
 */
function clearMargins(
  window: { x: number; y: number; width: number; height: number },
  scale: number,
) {
  const shift = zampaBallShift(CLEAR, PET_VIEWPORT, scale);
  const ball = {
    left: shift.dx + CLEAR.left,
    top: shift.dy + CLEAR.top,
    right: shift.dx + CLEAR.left + CLEAR.width,
    bottom: shift.dy + CLEAR.top + CLEAR.height,
  };
  return {
    left: ball.left,
    top: ball.top,
    right: window.width - ball.right,
    bottom: window.height - ball.bottom,
    ball,
    shift,
  };
}

/** The scale values the machine actually visits in a phase, in order. */
function scalesOf(phases: ZampaState['phase'][]): number[] {
  let s = startZampa(createZampaState(), false);
  const out: number[] = [];
  let guard = 0;
  while (s.phase !== 'done' && guard++ < 4000) {
    if (phases.includes(s.phase)) {
      const pose = zampaPose(s);
      if (out.length === 0 || out[out.length - 1] !== pose.scale) out.push(pose.scale);
    }
    s = stepZampa(s, DT);
  }
  return out;
}

test('the zampa final size keeps the mascot clear box inside the pet window', () => {
  assert.ok(ZAMPA.minScale >= 0.45, `minScale ${ZAMPA.minScale} must stay large enough for the clear box`);
  assert.ok(ZAMPA.minScale <= 0.55, 'the final window is still visibly small (about half)');
});

test('zampaBallShift is 0 at rest and centres the ball at the final size', () => {
  assert.deepEqual(zampaBallShift(CLEAR, PET_VIEWPORT, 1), { dx: 0, dy: 0 });
  const centre = zampaBallCentre(CLEAR);
  const final = zampaBallShift(CLEAR, PET_VIEWPORT, ZAMPA.minScale);
  const finalW = PET_VIEWPORT.width * ZAMPA.minScale;
  const finalH = PET_VIEWPORT.height * ZAMPA.minScale;
  assert.ok(Math.abs(centre.x + final.dx - finalW / 2) < 1e-9, 'ball centred horizontally in the small window');
  assert.ok(Math.abs(centre.y + final.dy - finalH / 2) < 1e-9, 'ball centred vertically in the small window');
  // The drift is monotonic toward the window centre as the window closes in.
  let previousDistance = Math.hypot(centre.x - PET_VIEWPORT.width / 2, centre.y - PET_VIEWPORT.height / 2);
  for (let k = 1; k <= 10; k++) {
    const scale = 1 - (1 - ZAMPA.minScale) * (k / 10);
    const shift = zampaBallShift(CLEAR, PET_VIEWPORT, scale);
    const windowCentre = { x: (PET_VIEWPORT.width * scale) / 2, y: (PET_VIEWPORT.height * scale) / 2 };
    const distance = Math.hypot(
      centre.x + shift.dx - windowCentre.x,
      centre.y + shift.dy - windowCentre.y,
    );
    assert.ok(distance < previousDistance + 1e-9, `ball centre approaches the window centre (step ${k})`);
    previousDistance = distance;
  }
});

test('every shrink, swallow and restore step keeps the clear box inside the window bounds', () => {
  const base = { x: 1000, y: 600, width: PET_VIEWPORT.width, height: PET_VIEWPORT.height };
  const win = fakeWindow(base);
  const shrinkScales = scalesOf(['shrink']);
  const restoreScales = scalesOf(['restore']).filter((s) => s !== ZAMPA.minScale);
  assert.ok(shrinkScales.length >= 9, `expected the start + >= 8 shrink steps, got ${shrinkScales.length}`);
  for (let i = 1; i < shrinkScales.length; i++) {
    assert.ok(shrinkScales[i] < shrinkScales[i - 1], 'shrink scales strictly decrease');
  }
  assert.ok(restoreScales.length >= 2, 'restore steps recorded');

  const begin = win.controller.handle({ phase: 'begin', anchor: { x: 0.5, y: 0.5 } });
  assert.equal(begin.ok, true);
  assert.deepEqual(win.peek(), base, 'begin does not move the window');

  let previousWidth = base.width;
  let previousRatio = 0;
  const shrinkMargins: number[] = [];
  for (const scale of shrinkScales) {
    if (scale === 1) continue;
    const step = win.controller.handle({ phase: 'step', scale });
    assert.equal(step.ok, true);
    const bounds = win.peek();
    const m = clearMargins(bounds, scale);
    const worst = Math.min(m.left, m.top, m.right, m.bottom);
    shrinkMargins.push(worst);
    assert.ok(
      worst >= 0,
      `scale ${scale}: clear box escapes the window (margins l:${m.left.toFixed(1)} t:${m.top.toFixed(1)} r:${m.right.toFixed(1)} b:${m.bottom.toFixed(1)})`,
    );
    assert.ok(bounds.width < previousWidth, 'window shrinks monotonically');
    previousWidth = bounds.width;
    // The ball dominates the frame more and more: it grows relative to it.
    const ratio = CLEAR.width / bounds.width;
    assert.ok(ratio > previousRatio, `ball-to-window ratio grows (${previousRatio} -> ${ratio})`);
    previousRatio = ratio;
  }
  // Full centring at the small final size: the ball sits in the window middle.
  const finalBounds = win.peek();
  const finalShift = zampaBallShift(CLEAR, PET_VIEWPORT, ZAMPA.minScale);
  const ballCentre = zampaBallCentre(CLEAR);
  assert.ok(Math.abs(finalShift.dx + ballCentre.x - finalBounds.width / 2) <= 1.5, 'ball centred horizontally at the small size');
  assert.ok(Math.abs(finalShift.dy + ballCentre.y - finalBounds.height / 2) <= 1.5, 'ball centred vertically at the small size');
  // The window stays where it was: the shrink is anchored on the base centre.
  assert.ok(Math.abs(finalBounds.x + finalBounds.width / 2 - (base.x + base.width / 2)) <= 1);
  assert.ok(Math.abs(finalBounds.y + finalBounds.height / 2 - (base.y + base.height / 2)) <= 1);
  // The clear box keeps a real breathing margin at the small size.
  assert.ok(Math.min(...shrinkMargins) >= 8, `clear box must keep a margin at every step (worst ${Math.min(...shrinkMargins).toFixed(1)})`);

  // Swallow: the window stays at the small size, ball still whole.
  const swallowMargins = clearMargins(finalBounds, ZAMPA.minScale);
  assert.ok(Math.min(swallowMargins.left, swallowMargins.top, swallowMargins.right, swallowMargins.bottom) >= 8,
    'the ball stays whole during the swallow');

  // Restore: every step keeps the ball whole and returns to the exact base.
  for (const scale of restoreScales) {
    const step = win.controller.handle({ phase: 'step', scale });
    assert.equal(step.ok, true);
    const bounds = win.peek();
    const m = clearMargins(bounds, scale);
    assert.ok(Math.min(m.left, m.top, m.right, m.bottom) >= 0, `restore scale ${scale}: clear box escapes the window`);
  }
  const end = win.controller.handle({ phase: 'end' });
  assert.equal(end.ok, true);
  assert.deepEqual(win.peek(), base, 'restore returns to the exact pre-effect size and position');
});
