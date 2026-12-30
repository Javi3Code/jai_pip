/**
 * The wave-2 instrument surface geometry (odd/tasks/pip-visual-fusion.md,
 * S1–S3): the owner's fusion of `02-cabina-instrumentos` (instrument band on
 * top + full-width ledger below) and `03-orbita-radial` (the orb as focal
 * point, the rack in an arc around it and the model panel opening as a radial
 * spoke from the orb).
 *
 * Pure module: NO DOM, NO React, NO three.js. App.tsx reads these numbers to
 * place the rack pills on the arc, draw the orbit ring and the spoke, and
 * dock the model panel so it never covers the ball.
 */

import {
  aspectOf,
  bodyPresence,
  cameraDistanceFor,
  framingSamplePoints,
  petBodyPresence,
  petCameraDistance,
  projectToNdc,
} from '../mascot/layout.ts';

export interface Size {
  width: number;
  height: number;
}

export interface Point {
  x: number;
  y: number;
}

export interface Rect {
  left: number;
  top: number;
  width: number;
  height: number;
}

/** The real pet window geometry (web/electron/main.cjs PET_WIDTH/PET_HEIGHT). */
export const PET_FRAME: Size = { width: 520, height: 480 };

/** Minimum distance kept between any docked surface and the window edge. */
export const FRAME_MARGIN = 12;

/** Gap between the orb's visible edge and the spoke start. */
export const SPOKE_GAP = 4;

/** Clearance kept between the orb and a surface docked beside it (at least
 * ORB_PANEL_CLEARANCE, growing with the ball so the radial spoke reads at
 * any viewport size). */
export const ORB_PANEL_CLEARANCE = 12;

/** The spoke's default bow: a fraction of the segment length (03's gentle arc). */
export const SPOKE_BEND = 0.25;

/** The orbit ring radius as a multiple of the orb's pixel radius. */
export const RING_FACTOR = 1.55;

/** Default droop (px) of the rack arc at the band's ends. */
export const RACK_ARC_DEPTH = 4;

/** Narrowest the radial model panel may shrink before docking elsewhere. */
export const MIN_PANEL_WIDTH = 140;

/** Top inset of the pet window's radial model panel (below the band). */
export const PET_PANEL_TOP = 96;

export interface ArcSlot {
  index: number;
  /** Position across the band, 0 (left end) .. 1 (right end). */
  t: number;
  /** Vertical droop in px (0 at the centre, `depth` at the ends). */
  lift: number;
}

/**
 * The rack arc across the instrument band: pills at the ends droop down so
 * the row curves around the orb below it. Deterministic, mirror-symmetric,
 * and flat when depth is 0 or the rack holds a single pill.
 */
export function rackArc(count: number, depth: number = RACK_ARC_DEPTH): ArcSlot[] {
  if (count <= 0) return [];
  if (count === 1) return [{ index: 0, t: 0.5, lift: 0 }];
  const slots: ArcSlot[] = [];
  for (let i = 0; i < count; i++) {
    const t = i / (count - 1);
    const d = 2 * t - 1;
    slots.push({ index: i, t, lift: Math.round(depth * d * d * 100) / 100 });
  }
  return slots;
}

/** The orb's layout centre: the viewport centre, where the camera aims. */
export function orbCenter(viewport: Size): Point {
  return { x: viewport.width / 2, y: viewport.height / 2 };
}

/**
 * The orb's apparent radius in CSS pixels: the same presence metric the
 * vector framing solve uses (`./mascot/layout.ts`), so the ring and the
 * spoke track the rendered ball at any viewport and in the halved pet solve.
 */
export function orbPixelRadius(viewport: Size, desktopPet: boolean): number {
  const presence = desktopPet ? petBodyPresence(viewport) : bodyPresence(viewport);
  return (presence * viewport.height) / 2;
}

export interface OrbitRing {
  center: Point;
  radius: number;
}

/** The dashed orbit ring: concentric with the orb and outside it. */
export function orbitRing(viewport: Size, desktopPet: boolean): OrbitRing {
  const center = orbCenter(viewport);
  const radius = orbPixelRadius(viewport, desktopPet) * RING_FACTOR;
  return { center, radius };
}

export interface OrbDisc {
  center: Point;
  radius: number;
}

export interface Spoke {
  from: Point;
  to: Point;
}

/** Clear margin (px) kept between the mascot's full bounding box and every
 * surface (instrument band, ledger, model panel). */
export const FORM_MARGIN = 10;

/** Pet instrument band geometry (top full-width dark band above the orb). */
export const PET_BAND_INSET = 12;
export const PET_BAND_TOP = 6;
export const PET_BAND_HEIGHT = 59;

/** Pet ledger inset and bottom margin (bottom-docked full-width ledger). */
export const PET_LEDGER_INSET = 10;
export const PET_LEDGER_BOTTOM = 9;

/** Browser rail geometry (band + model panel left, ledger right). */
export const BROWSER_BAND_WIDTH = 258;
export const BROWSER_BAND_HEIGHT = 134;
export const BROWSER_RAIL_GAP = 14;
export const BROWSER_LEDGER_TOP = 36;
export const BROWSER_LEDGER_BOTTOM = 36;
export const MIN_BAND_RAIL_WIDTH = 240;
export const MIN_LEDGER_RAIL_WIDTH = 280;

/** The mascot's full bounding box (all evolution stages, ticks and feet) in
 * CSS pixels for a viewport: the framing sample envelope projected through
 * the app camera, so it tracks the real rendered form exactly. Pure. */
export function mascotFormBox(viewport: Size, desktopPet: boolean): Rect {
  const distance = desktopPet ? petCameraDistance(viewport) : cameraDistanceFor(viewport);
  const aspect = aspectOf(viewport);
  let minNx = Infinity;
  let maxNx = -Infinity;
  let minNy = Infinity;
  let maxNy = -Infinity;
  for (const point of framingSamplePoints()) {
    const [nx, ny] = projectToNdc(point, distance, aspect);
    if (nx < minNx) minNx = nx;
    if (nx > maxNx) maxNx = nx;
    if (ny < minNy) minNy = ny;
    if (ny > maxNy) maxNy = ny;
  }
  const left = ((minNx + 1) / 2) * viewport.width;
  const right = ((maxNx + 1) / 2) * viewport.width;
  const top = ((1 - maxNy) / 2) * viewport.height;
  const bottom = ((1 - minNy) / 2) * viewport.height;
  return { left, top, width: right - left, height: bottom - top };
}

/** Grow a rect by `margin` on every side. Pure. */
export function inflateRect(rect: Rect, margin: number): Rect {
  return {
    left: rect.left - margin,
    top: rect.top - margin,
    width: rect.width + margin * 2,
    height: rect.height + margin * 2,
  };
}

/** Strict rectangle intersection: touching edges are clear. Pure. */
export function rectsIntersect(a: Rect, b: Rect): boolean {
  return (
    a.left < b.left + b.width &&
    a.left + a.width > b.left &&
    a.top < b.top + b.height &&
    a.top + a.height > b.top
  );
}

function translateRect(rect: Rect, shift: Point): Rect {
  return { left: rect.left + shift.x, top: rect.top + shift.y, width: rect.width, height: rect.height };
}

export interface LedgerSlot {
  left: number;
  top: number;
  width: number;
  maxHeight: number;
}

export type SurfaceMode = 'pet' | 'rails' | 'stack';

export interface SurfaceLayout {
  mode: SurfaceMode;
  /** Canvas translation applied to the mascot (pet mode docks it top-left). */
  shift: Point;
  /** The mascot's full form bounding box after the shift. */
  formBox: Rect;
  /** formBox inflated by FORM_MARGIN: must not intersect any surface. */
  formClearBox: Rect;
  band: Rect;
  ledger: LedgerSlot;
  panel: Rect;
  orb: OrbDisc;
  ring: OrbitRing;
  spoke: Spoke;
}

function spokeFromOrb(orb: OrbDisc, panel: Rect): Spoke {
  const panelCenter = { x: panel.left + panel.width / 2, y: panel.top + panel.height / 2 };
  const dx = panelCenter.x - orb.center.x;
  const dy = panelCenter.y - orb.center.y;
  const dist = Math.hypot(dx, dy);
  const ux = dist > 0 ? dx / dist : 1;
  const uy = dist > 0 ? dy / dist : 0;
  return {
    from: {
      x: orb.center.x + ux * (orb.radius + SPOKE_GAP),
      y: orb.center.y + uy * (orb.radius + SPOKE_GAP),
    },
    to: rectEdgeToward(panel, orb.center),
  };
}

/** The bound orbit ring: concentric with the orb, outside it and capped so it
 * stays clear of the nearest surface (a decorative circle never dives into a
 * panel). Pure. */
function boundedRing(orb: OrbDisc, surfaces: Rect[]): OrbitRing {
  let gap = Infinity;
  for (const rect of surfaces) {
    const dx = Math.max(rect.left - orb.center.x, 0, orb.center.x - (rect.left + rect.width));
    const dy = Math.max(rect.top - orb.center.y, 0, orb.center.y - (rect.top + rect.height));
    if (dx === 0 && dy === 0) continue;
    gap = Math.min(gap, Math.hypot(dx, dy));
  }
  const ideal = orb.radius * RING_FACTOR;
  const radius = Number.isFinite(gap)
    ? Math.max(orb.radius + 4, Math.min(ideal, gap - 6))
    : ideal;
  return { center: orb.center, radius };
}

/**
 * The whole wave-2 surface layout for a viewport:
 * - pet (520×480 desktop pet): the instrument band on top, the mascot docked
 *   top-left below it (canvas shifted), the radial model panel to its right
 *   and the full-width ledger at the bottom — the orb's box + margin never
 *   intersects a surface.
 * - rails (wide browser): the instrument band and model panel in the left
 *   rail, the ledger in the right rail, the big centred orb in between — the
 *   orb's box + margin never intersects a surface.
 * - stack (narrow browser): the mascot fills the window; band/ledger keep
 *   their top/bottom docking and the model panel docks right of the orb
 *   (clamped inside the frame).
 */
export function surfaceLayout(options: {
  viewport: Size;
  desktopPet: boolean;
  panel: { width: number; height: number };
}): SurfaceLayout {
  const { viewport, desktopPet, panel } = options;
  const baseForm = mascotFormBox(viewport, desktopPet);
  const radius = orbPixelRadius(viewport, desktopPet);

  if (desktopPet) {
    const band: Rect = {
      left: PET_BAND_INSET,
      top: PET_BAND_TOP,
      width: viewport.width - PET_BAND_INSET * 2,
      height: PET_BAND_HEIGHT,
    };
    // Dock the mascot top-left below the band; never let its clear box touch
    // the band.
    const shift: Point = {
      x: round1(PET_BAND_INSET - baseForm.left),
      y: round1(band.top + band.height + FORM_MARGIN + 1 - baseForm.top),
    };
    const formBox = translateRect(baseForm, shift);
    const ledgerTop = Math.ceil(formBox.top + formBox.height + FORM_MARGIN) + 1;
    const ledger: LedgerSlot = {
      left: PET_LEDGER_INSET,
      top: ledgerTop,
      width: viewport.width - PET_LEDGER_INSET * 2,
      maxHeight: viewport.height - PET_LEDGER_BOTTOM - ledgerTop,
    };
    const panelRect: Rect = {
      left: viewport.width - FRAME_MARGIN - panel.width,
      top: band.top + band.height + FORM_MARGIN + 6,
      width: panel.width,
      height: panel.height,
    };
    const orb: OrbDisc = {
      center: {
        x: viewport.width / 2 + shift.x,
        y: viewport.height / 2 + shift.y,
      },
      radius,
    };
    return {
      mode: 'pet',
      shift,
      formBox,
      formClearBox: inflateRect(formBox, FORM_MARGIN),
      band,
      ledger,
      panel: panelRect,
      orb,
      ring: boundedRing(orb, [band, panelRect]),
      spoke: spokeFromOrb(orb, panelRect),
    };
  }

  const leftSpace = baseForm.left - FORM_MARGIN - FRAME_MARGIN;
  const rightSpace =
    viewport.width - (baseForm.left + baseForm.width) - FORM_MARGIN - FRAME_MARGIN;
  const orb: OrbDisc = { center: orbCenter(viewport), radius };

  if (leftSpace >= MIN_BAND_RAIL_WIDTH && rightSpace >= MIN_LEDGER_RAIL_WIDTH) {
    const railWidth = Math.min(BROWSER_BAND_WIDTH, Math.floor(leftSpace));
    const band: Rect = {
      left: FRAME_MARGIN,
      top: FRAME_MARGIN,
      width: railWidth,
      height: BROWSER_BAND_HEIGHT,
    };
    const panelRect: Rect = {
      left: FRAME_MARGIN,
      top: band.top + band.height + BROWSER_RAIL_GAP,
      width: railWidth,
      height: panel.height,
    };
    const ledgerLeft = Math.ceil(baseForm.left + baseForm.width + FORM_MARGIN) + 1;
    const ledger: LedgerSlot = {
      left: ledgerLeft,
      top: BROWSER_LEDGER_TOP,
      width: viewport.width - FRAME_MARGIN - ledgerLeft,
      maxHeight: viewport.height - BROWSER_LEDGER_TOP - BROWSER_LEDGER_BOTTOM,
    };
    return {
      mode: 'rails',
      shift: { x: 0, y: 0 },
      formBox: baseForm,
      formClearBox: inflateRect(baseForm, FORM_MARGIN),
      band,
      ledger,
      panel: panelRect,
      orb,
      ring: boundedRing(orb, [band, panelRect, { left: ledger.left, top: ledger.top, width: ledger.width, height: ledger.maxHeight }]),
      spoke: spokeFromOrb(orb, panelRect),
    };
  }

  // Stack fallback (narrow browser): band top-centred, ledger bottom-docked,
  // model panel right of the orb clamped inside the margins.
  const stacked = modelSpokeLayout({ viewport, desktopPet, panel });
  return {
    mode: 'stack',
    shift: { x: 0, y: 0 },
    formBox: baseForm,
    formClearBox: inflateRect(baseForm, FORM_MARGIN),
    band: {
      left: FRAME_MARGIN,
      top: FRAME_MARGIN,
      width: viewport.width - FRAME_MARGIN * 2,
      height: BROWSER_BAND_HEIGHT,
    },
    ledger: {
      left: FRAME_MARGIN,
      top: Math.round(viewport.height * 0.55),
      width: viewport.width - FRAME_MARGIN * 2,
      maxHeight: Math.round(viewport.height * 0.42),
    },
    panel: stacked.panel,
    orb,
    ring: stacked.ring,
    spoke: stacked.spoke,
  };
}

export interface ModelSpokeLayout {
  panel: Rect;
  orb: OrbDisc;
  ring: OrbitRing;
  spoke: Spoke;
}

function clamp(value: number, min: number, max: number): number {
  if (max < min) return min;
  return Math.min(Math.max(value, min), max);
}

/**
 * The point on a rectangle's boundary along the ray from its centre toward
 * `target` (the edge the target is looking at). When the target sits at the
 * centre, the centre itself is returned.
 */
export function rectEdgeToward(rect: Rect, target: Point): Point {
  const cx = rect.left + rect.width / 2;
  const cy = rect.top + rect.height / 2;
  const dx = target.x - cx;
  const dy = target.y - cy;
  if (dx === 0 && dy === 0) return { x: cx, y: cy };
  const tx = dx === 0 ? Infinity : (dx > 0 ? rect.left + rect.width - cx : rect.left - cx) / dx;
  const ty = dy === 0 ? Infinity : (dy > 0 ? rect.top + rect.height - cy : rect.top - cy) / dy;
  const t = Math.min(tx, ty);
  return { x: cx + dx * t, y: cy + dy * t };
}

/**
 * Place the model panel as a radial spoke from the orb: docked to the right
 * of the ball, clamped inside the frame's margins and shrunk when the frame
 * is too narrow to keep the ball clear. The spoke runs from the orb's edge
 * to the panel's edge facing the orb.
 */
export function modelSpokeLayout(options: {
  viewport: Size;
  desktopPet: boolean;
  panel: { width: number; height: number };
}): ModelSpokeLayout {
  const { viewport, desktopPet, panel } = options;
  const center = orbCenter(viewport);
  const radius = orbPixelRadius(viewport, desktopPet);

  const desiredWidth = Math.min(
    panel.width,
    Math.max(MIN_PANEL_WIDTH, viewport.width - FRAME_MARGIN * 2),
  );
  const desiredHeight = Math.min(
    panel.height,
    Math.max(80, viewport.height - FRAME_MARGIN * 2),
  );

  // Dock right of the ball: keep ORB_PANEL_CLEARANCE between the orb edge and
  // the panel. When the frame is too narrow, shrink down to MIN_PANEL_WIDTH;
  // below that, fall back to the right margin (honest clamping).
  const clearance = Math.max(ORB_PANEL_CLEARANCE, radius * 0.18);
  const minLeftForOrb = center.x + radius + clearance;
  const roomRight = viewport.width - FRAME_MARGIN - minLeftForOrb;
  let width: number;
  let left: number;
  if (roomRight >= MIN_PANEL_WIDTH) {
    width = Math.min(desiredWidth, roomRight);
    left = minLeftForOrb;
  } else {
    width = desiredWidth;
    left = viewport.width - FRAME_MARGIN - width;
  }
  width = Math.max(MIN_PANEL_WIDTH, width);
  left = clamp(left, FRAME_MARGIN, viewport.width - FRAME_MARGIN - width);

  const top = desktopPet
    ? clamp(PET_PANEL_TOP, FRAME_MARGIN, viewport.height - FRAME_MARGIN - desiredHeight)
    : clamp(
        center.y - radius * 0.85,
        FRAME_MARGIN,
        viewport.height - FRAME_MARGIN - desiredHeight,
      );

  const rect: Rect = {
    left: Math.round(left),
    top: Math.round(top),
    width: Math.round(width),
    height: Math.round(desiredHeight),
  };

  const panelCenter: Point = {
    x: rect.left + rect.width / 2,
    y: rect.top + rect.height / 2,
  };
  const dx = panelCenter.x - center.x;
  const dy = panelCenter.y - center.y;
  const dist = Math.hypot(dx, dy);
  const ux = dist > 0 ? dx / dist : 1;
  const uy = dist > 0 ? dy / dist : 0;

  return {
    panel: rect,
    orb: { center, radius },
    ring: orbitRing(viewport, desktopPet),
    spoke: {
      from: {
        x: center.x + ux * (radius + SPOKE_GAP),
        y: center.y + uy * (radius + SPOKE_GAP),
      },
      to: rectEdgeToward(rect, center),
    },
  };
}

function round1(value: number): number {
  return Math.round(value * 10) / 10;
}

/**
 * The spoke's SVG path: a quadratic from the orb edge to the panel edge,
 * bowed by `bend` (fraction of the segment length; 0 is straight).
 */
export function spokePath(from: Point, to: Point, bend: number = SPOKE_BEND): string {
  const mx = (from.x + to.x) / 2;
  const my = (from.y + to.y) / 2;
  const dx = to.x - from.x;
  const dy = to.y - from.y;
  const cx = mx - dy * bend;
  const cy = my + dx * bend;
  return `M ${round1(from.x)} ${round1(from.y)} Q ${round1(cx)} ${round1(cy)} ${round1(to.x)} ${round1(to.y)}`;
}
