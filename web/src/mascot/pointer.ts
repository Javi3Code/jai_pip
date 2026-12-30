/**
 * Pointer coordinates → scene NDC, relative to the canvas's own bounding rect.
 *
 * The wave-2 pet window docks the mascot with a CSS transform on the canvas
 * (web/src/App.tsx, `--pip-shift-x/y`), so window-viewport math
 * (`clientX / innerWidth`) projects the pointer away from the rendered ball
 * (a hit-testing / pointer-follow offset bug). `getBoundingClientRect()`
 * already carries the accumulated transform, so it is correct both in the
 * docked pet window and in the unshifted browser stage.
 *
 * Pure: no DOM, no three.js — callers pass the rect they read.
 */

export interface PointerRect {
  left: number;
  top: number;
  width: number;
  height: number;
}

export interface Ndc {
  x: number;
  y: number;
}

/** Client coordinates mapped into NDC (−1..1, +y up) for `rect`. A degenerate
 * zero-size rect falls back to 1 so the result stays finite. Pure. */
export function pointerNdc(clientX: number, clientY: number, rect: PointerRect): Ndc {
  const width = rect.width > 0 ? rect.width : 1;
  const height = rect.height > 0 ? rect.height : 1;
  return {
    x: ((clientX - rect.left) / width) * 2 - 1,
    y: 1 - ((clientY - rect.top) / height) * 2,
  };
}
