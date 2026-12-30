// Unit tests for the wave-2 instrument-surface pure geometry
// (web/src/surface/layout.ts, odd/tasks/pip-visual-fusion.md S1–S3): the
// rack arc in the top band, the orbit ring around the orb and the model
// panel opening as a radial spoke from the orb. NO DOM, NO three.js.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { bodyPresence, petBodyPresence } from '../mascot/layout.ts';
import {
  FORM_MARGIN,
  FRAME_MARGIN,
  PET_FRAME,
  SPOKE_GAP,
  inflateRect,
  mascotFormBox,
  modelSpokeLayout,
  orbCenter,
  orbPixelRadius,
  orbitRing,
  rackArc,
  rectEdgeToward,
  rectsIntersect,
  spokePath,
  surfaceLayout,
  type Rect,
} from './layout.ts';

/** Distance from a point to a rectangle (0 when inside). */
function distanceToRect(point: { x: number; y: number }, rect: Rect): number {
  const dx = Math.max(rect.left - point.x, 0, point.x - (rect.left + rect.width));
  const dy = Math.max(rect.top - point.y, 0, point.y - (rect.top + rect.height));
  return Math.hypot(dx, dy);
}

/** Whether a point lies on the boundary of (or outside) a rectangle. */
function onRectBoundary(p: { x: number; y: number }, rect: Rect): boolean {
  const eps = 1e-6;
  const withinX = p.x >= rect.left - eps && p.x <= rect.left + rect.width + eps;
  const withinY = p.y >= rect.top - eps && p.y <= rect.top + rect.height + eps;
  const onEdge =
    Math.abs(p.x - rect.left) < eps ||
    Math.abs(p.x - (rect.left + rect.width)) < eps ||
    Math.abs(p.y - rect.top) < eps ||
    Math.abs(p.y - (rect.top + rect.height)) < eps;
  return withinX && withinY && onEdge;
}

test('rackArc returns no slots for an empty rack', () => {
  assert.deepEqual(rackArc(0), []);
});

test('rackArc places a single pill flat at the centre of the band', () => {
  assert.deepEqual(rackArc(1), [{ index: 0, t: 0.5, lift: 0 }]);
});

test('rackArc is a symmetric arc that droops at the ends and lifts the centre', () => {
  const slots = rackArc(5, 8);
  assert.equal(slots.length, 5);
  assert.deepEqual(
    slots.map((s) => s.index),
    [0, 1, 2, 3, 4],
  );
  for (let i = 0; i < slots.length; i++) {
    assert(Math.abs(slots[i].t - i / 4) < 1e-9, 't is evenly spaced across the row');
    assert(slots[i].lift >= 0 && slots[i].lift <= 8, 'lift stays within the declared depth');
    const mirrorLift: number = slots[slots.length - 1 - i].lift;
    assert.equal(slots[i].lift, mirrorLift, 'the arc is mirror-symmetric');
  }
  assert.equal(slots[2].lift, 0, 'the centre pill sits at the top of the arc');
  assert(slots[0].lift > slots[1].lift, 'the ends droop further than the inner slots');
  assert.equal(slots[0].lift, 8, 'the end slots reach the full depth');
});

test('rackArc is deterministic', () => {
  assert.deepEqual(rackArc(8), rackArc(8));
  assert.equal(rackArc(8).length, 8);
});

test('rackArc tolerates a zero depth (flat band)', () => {
  assert.deepEqual(
    rackArc(3, 0).map((s) => s.lift),
    [0, 0, 0],
  );
});

test('the orb centre is the viewport centre', () => {
  assert.deepEqual(orbCenter(PET_FRAME), { x: 260, y: 240 });
  assert.deepEqual(orbCenter({ width: 1280, height: 800 }), { x: 640, y: 400 });
});

test('the pet orb renders at half the browser pixel radius', () => {
  const browser = orbPixelRadius(PET_FRAME, false);
  const pet = orbPixelRadius(PET_FRAME, true);
  assert(browser > 0 && pet > 0);
  assert(Math.abs(pet - browser / 2) < 1e-9, 'the pet solve halves the orb radius');
  // Same math the vector layout uses for the framing metric.
  assert(Math.abs(browser - (bodyPresence(PET_FRAME) * PET_FRAME.height) / 2) < 1e-9);
  assert(Math.abs(pet - (petBodyPresence(PET_FRAME) * PET_FRAME.height) / 2) < 1e-9);
});

test('the orbit ring is concentric with the orb and sits outside it', () => {
  for (const viewport of [PET_FRAME, { width: 1280, height: 800 }]) {
    for (const desktopPet of [false, true]) {
      const ring = orbitRing(viewport, desktopPet);
      const orb = { center: orbCenter(viewport), radius: orbPixelRadius(viewport, desktopPet) };
      assert.deepEqual(ring.center, orb.center, 'the ring shares the orb centre');
      assert(ring.radius > orb.radius, 'the ring circles outside the ball');
      assert(
        ring.radius < Math.hypot(viewport.width, viewport.height) / 2,
        'the ring stays inside the frame',
      );
    }
  }
});

test('the model panel in the pet window is docked inside the frame without covering the orb', () => {
  const layout = modelSpokeLayout({
    viewport: PET_FRAME,
    desktopPet: true,
    panel: { width: 164, height: 150 },
  });
  const panel = layout.panel;
  assert(panel.left >= FRAME_MARGIN - 1e-9);
  assert(panel.top >= FRAME_MARGIN - 1e-9);
  assert(panel.left + panel.width <= PET_FRAME.width - FRAME_MARGIN + 1e-9);
  assert(panel.top + panel.height <= PET_FRAME.height - FRAME_MARGIN + 1e-9);
  assert.equal(panel.width, 164);
  assert.equal(panel.height, 150);
  assert(
    distanceToRect(layout.orb.center, panel) >= layout.orb.radius,
    'the panel never covers the orb disc',
  );
  assert(panel.left > layout.orb.center.x, 'the panel docks right of the orb');
});

test('the pet model panel shrinks rather than covering the orb when the request is too wide', () => {
  const layout = modelSpokeLayout({
    viewport: PET_FRAME,
    desktopPet: true,
    panel: { width: 260, height: 150 },
  });
  const panel = layout.panel;
  assert(panel.width < 260, 'the panel yields width instead of covering the ball');
  assert(panel.width >= 140, 'the panel keeps a usable minimum width');
  assert(panel.left + panel.width <= PET_FRAME.width - FRAME_MARGIN + 1e-9);
  assert(distanceToRect(layout.orb.center, panel) >= layout.orb.radius - 1e-9);
});

test('the model panel opens as a radial spoke from the orb edge to the panel edge', () => {
  for (const [viewport, desktopPet, size] of [
    [PET_FRAME, true, { width: 164, height: 150 }],
    [{ width: 1280, height: 800 }, false, { width: 264, height: 200 }],
  ] as const) {
    const layout = modelSpokeLayout({ viewport, desktopPet, panel: size });
    const { center, radius } = layout.orb;
    const { from, to } = layout.spoke;

    const fromDist = Math.hypot(from.x - center.x, from.y - center.y);
    assert(Math.abs(fromDist - (radius + SPOKE_GAP)) < 1e-6, 'the spoke starts on the orb edge');

    assert(onRectBoundary(to, layout.panel), 'the spoke ends on the panel edge');
    assert.equal(
      to.x,
      rectEdgeToward(layout.panel, center).x,
      'the spoke lands on the panel edge facing the orb',
    );
    assert.equal(to.y, rectEdgeToward(layout.panel, center).y);

    // The spoke is radial: from, orb centre and to are collinear, pointing
    // outward from the orb toward the panel.
    const panelCenter = {
      x: layout.panel.left + layout.panel.width / 2,
      y: layout.panel.top + layout.panel.height / 2,
    };
    const dirX = panelCenter.x - center.x;
    const dirY = panelCenter.y - center.y;
    const spokeX = to.x - center.x;
    const spokeY = to.y - center.y;
    const cross = Math.abs(dirX * spokeY - dirY * spokeX) / (Math.hypot(dirX, dirY) || 1);
    assert(cross < 1e-6, 'the spoke lies on the radial line to the panel centre');
    assert(dirX * spokeX + dirY * spokeY > 0, 'the spoke points at the panel');
    assert(
      Math.hypot(to.x - center.x, to.y - center.y) > radius,
      'the spoke extends beyond the orb',
    );
    assert.deepEqual(layout.ring, orbitRing(viewport, desktopPet));
  }
});

test('the browser model panel is clamped inside the frame and right of the orb', () => {
  const layout = modelSpokeLayout({
    viewport: { width: 1280, height: 800 },
    desktopPet: false,
    panel: { width: 264, height: 200 },
  });
  const panel = layout.panel;
  assert(panel.left >= FRAME_MARGIN);
  assert(panel.top >= FRAME_MARGIN);
  assert(panel.left + panel.width <= 1280 - FRAME_MARGIN);
  assert(panel.top + panel.height <= 800 - FRAME_MARGIN);
  assert(panel.left > layout.orb.center.x);
});

test('a cramped viewport clamps the model panel inside the margins without breaking the spoke', () => {
  for (const viewport of [
    { width: 320, height: 300 },
    { width: 520, height: 260 },
  ]) {
    const layout = modelSpokeLayout({
      viewport,
      desktopPet: false,
      panel: { width: 264, height: 200 },
    });
    const panel = layout.panel;
    assert(panel.left >= FRAME_MARGIN - 1e-9);
    assert(panel.top >= FRAME_MARGIN - 1e-9);
    assert(panel.left + panel.width <= viewport.width - FRAME_MARGIN + 1e-9);
    assert(panel.top + panel.height <= viewport.height - FRAME_MARGIN + 1e-9);
    assert(panel.width > 0 && panel.height > 0);
    assert(onRectBoundary(layout.spoke.to, panel));
    assert(
      Math.abs(
        Math.hypot(
          layout.spoke.from.x - layout.orb.center.x,
          layout.spoke.from.y - layout.orb.center.y,
        ) -
          (layout.orb.radius + SPOKE_GAP),
      ) < 1e-6,
    );
  }
});

test('rectEdgeToward exits the rectangle on the edge facing the target', () => {
  const rect = { left: 100, top: 100, width: 200, height: 100 };
  assert.deepEqual(rectEdgeToward(rect, { x: 0, y: 150 }), { x: 100, y: 150 });
  assert.deepEqual(rectEdgeToward(rect, { x: 400, y: 150 }), { x: 300, y: 150 });
  assert.deepEqual(rectEdgeToward(rect, { x: 200, y: 0 }), { x: 200, y: 100 });
  assert.deepEqual(rectEdgeToward(rect, { x: 200, y: 400 }), { x: 200, y: 200 });
  assert.deepEqual(rectEdgeToward(rect, { x: 200, y: 150 }), { x: 200, y: 150 });
});

test('spokePath draws from the orb to the panel, with a deterministic bend', () => {
  const from = { x: 10, y: 20 };
  const to = { x: 110, y: 120 };
  const path = spokePath(from, to);
  assert(path.startsWith('M 10 20 Q '), 'path starts at the orb edge');
  assert(path.endsWith(' 110 120'), 'path ends at the panel edge');
  assert.equal(path, spokePath(from, to), 'deterministic');
  const straight = spokePath(from, to, 0);
  assert.equal(straight, 'M 10 20 Q 60 70 110 120', 'zero bend is a straight quadratic');
});

test('mascotFormBox frames the whole form and halves in the pet solve', () => {
  const browser = mascotFormBox(PET_FRAME, false);
  const pet = mascotFormBox(PET_FRAME, true);
  assert(browser.width > 0 && browser.height > 0);
  assert(pet.width > 0 && pet.height > 0);
  // The pet solve doubles the camera distance: perspective keeps it slightly
  // more than half, inside the same ~half-size band the pet window uses.
  const ratioX = pet.width / browser.width;
  const ratioY = pet.height / browser.height;
  assert(ratioX > 0.44 && ratioX < 0.56, `pet form width ratio ${ratioX}`);
  assert(ratioY > 0.44 && ratioY < 0.56, `pet form height ratio ${ratioY}`);
  assert(pet.width < browser.width && pet.height < browser.height);
  // The envelope contains the whole orb disc around the viewport centre.
  const orb = orbCenter(PET_FRAME);
  const orbRadius = orbPixelRadius(PET_FRAME, false);
  assert(browser.left <= orb.x - orbRadius);
  assert(browser.left + browser.width >= orb.x + orbRadius);
  assert(browser.top <= orb.y - orbRadius);
  assert(browser.top + browser.height >= orb.y + orbRadius);
  // The envelope must contain the whole rendered form (it is the conservative
  // framing sample: body + accessories + ticks + feet).
  assert(browser.width > 2 * orbRadius);
  assert(pet.width > 2 * orbPixelRadius(PET_FRAME, true));
});

test('inflateRect grows every side; rectsIntersect treats touching edges as clear', () => {
  const a = { left: 10, top: 20, width: 30, height: 40 };
  assert.deepEqual(inflateRect(a, 5), { left: 5, top: 15, width: 40, height: 50 });
  assert(rectsIntersect(a, { left: 20, top: 30, width: 30, height: 40 }));
  assert(!rectsIntersect(a, { left: 40, top: 20, width: 10, height: 40 }), 'touching edges are clear');
  assert(!rectsIntersect(a, { left: 0, top: 0, width: 10, height: 20 }), 'corner touching is clear');
});

test('the pet surface keeps the orb box + margin clear of band, ledger and model panel', () => {
  const layout = surfaceLayout({
    viewport: PET_FRAME,
    desktopPet: true,
    panel: { width: 164, height: 134 },
  });
  assert.equal(layout.mode, 'pet');
  assert(layout.formBox.left >= 0 && layout.formBox.top >= 0);
  assert(layout.formBox.left + layout.formBox.width <= PET_FRAME.width);
  assert(layout.formBox.top + layout.formBox.height <= PET_FRAME.height);
  assert.deepEqual(layout.formClearBox, inflateRect(layout.formBox, FORM_MARGIN));

  const ledgerRect: Rect = {
    left: layout.ledger.left,
    top: layout.ledger.top,
    width: layout.ledger.width,
    height: layout.ledger.maxHeight,
  };
  assert(!rectsIntersect(layout.formClearBox, layout.band), 'orb clear box vs band');
  assert(!rectsIntersect(layout.formClearBox, ledgerRect), 'orb clear box vs ledger');
  assert(!rectsIntersect(layout.formClearBox, layout.panel), 'orb clear box vs model panel');
  assert(!rectsIntersect(layout.panel, layout.band), 'model panel vs band');
  assert(!rectsIntersect(layout.panel, ledgerRect), 'model panel vs ledger');
  assert(!rectsIntersect(layout.band, ledgerRect), 'band vs ledger');

  // The ledger keeps a readable height with room for the prompt row.
  assert(layout.ledger.maxHeight >= 180, `ledger height ${layout.ledger.maxHeight}`);
  assert(layout.ledger.top + layout.ledger.maxHeight <= PET_FRAME.height);

  // Panel and ledger stay inside the frame margins.
  assert(layout.panel.left >= FRAME_MARGIN && layout.panel.top >= FRAME_MARGIN);
  assert(layout.panel.left + layout.panel.width <= PET_FRAME.width - FRAME_MARGIN);
  assert(layout.ledger.left >= 0 && layout.ledger.left + layout.ledger.width <= PET_FRAME.width);

  // The shift moves the form box to its docked position and the orb follows.
  const base = mascotFormBox(PET_FRAME, true);
  assert(Math.abs(layout.formBox.left - (base.left + layout.shift.x)) < 1e-6);
  assert(Math.abs(layout.formBox.top - (base.top + layout.shift.y)) < 1e-6);
  assert(Math.abs(layout.orb.center.x - (PET_FRAME.width / 2 + layout.shift.x)) < 1e-6);
  assert(Math.abs(layout.orb.center.y - (PET_FRAME.height / 2 + layout.shift.y)) < 1e-6);

  // The radial spoke runs from the orb edge to the panel edge facing the orb.
  assert(onRectBoundary(layout.spoke.to, layout.panel));
  assert(
    Math.abs(
      Math.hypot(
        layout.spoke.from.x - layout.orb.center.x,
        layout.spoke.from.y - layout.orb.center.y,
      ) -
        (layout.orb.radius + SPOKE_GAP),
    ) < 1e-6,
  );
});

test('the 1280x800 browser surface keeps the orb box + margin clear of every panel (rails)', () => {
  const viewport = { width: 1280, height: 800 };
  const layout = surfaceLayout({
    viewport,
    desktopPet: false,
    panel: { width: 258, height: 200 },
  });
  assert.equal(layout.mode, 'rails');
  assert.deepEqual(layout.shift, { x: 0, y: 0 });
  assert.deepEqual(layout.formBox, mascotFormBox(viewport, false));
  assert.deepEqual(layout.formClearBox, inflateRect(layout.formBox, FORM_MARGIN));

  const ledgerRect: Rect = {
    left: layout.ledger.left,
    top: layout.ledger.top,
    width: layout.ledger.width,
    height: layout.ledger.maxHeight,
  };
  assert(!rectsIntersect(layout.formClearBox, layout.band), 'orb clear box vs band');
  assert(!rectsIntersect(layout.formClearBox, ledgerRect), 'orb clear box vs ledger');
  assert(!rectsIntersect(layout.formClearBox, layout.panel), 'orb clear box vs model panel');
  assert(!rectsIntersect(layout.panel, layout.band), 'model panel vs band');
  assert(!rectsIntersect(layout.panel, ledgerRect), 'model panel vs ledger');
  assert(!rectsIntersect(layout.band, ledgerRect), 'band vs ledger');

  for (const rect of [layout.band, layout.panel, ledgerRect]) {
    assert(rect.left >= FRAME_MARGIN - 1e-9);
    assert(rect.top >= FRAME_MARGIN - 1e-9);
    assert(rect.left + rect.width <= viewport.width - FRAME_MARGIN + 1e-9);
  }
  assert(layout.ledger.maxHeight >= 300, `ledger height ${layout.ledger.maxHeight}`);
  assert(onRectBoundary(layout.spoke.to, layout.panel));
});

test('a narrow browser viewport falls back to stack mode with a valid panel and spoke', () => {
  const layout = surfaceLayout({
    viewport: PET_FRAME,
    desktopPet: false,
    panel: { width: 264, height: 200 },
  });
  assert.equal(layout.mode, 'stack');
  assert(layout.panel.left >= FRAME_MARGIN - 1e-9);
  assert(layout.panel.top >= FRAME_MARGIN - 1e-9);
  assert(layout.panel.left + layout.panel.width <= PET_FRAME.width - FRAME_MARGIN + 1e-9);
  assert(layout.panel.top + layout.panel.height <= PET_FRAME.height - FRAME_MARGIN + 1e-9);
  assert(onRectBoundary(layout.spoke.to, layout.panel));
  assert(
    Math.abs(
      Math.hypot(
        layout.spoke.from.x - layout.orb.center.x,
        layout.spoke.from.y - layout.orb.center.y,
      ) -
        (layout.orb.radius + SPOKE_GAP),
    ) < 1e-6,
  );
});
