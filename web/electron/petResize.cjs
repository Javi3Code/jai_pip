/**
 * Pure pet-window resize controller for the "zampa" eating effect (S2).
 *
 * No electron import, no globals: electron/main.cjs wires it to a
 * BrowserWindow's getBounds/setBounds, and the unit tests in
 * src/surface/petResize.test.ts pin the validation and the bounds math.
 *
 * Contract:
 *  - payloads are validated: `{phase:'begin', anchor?:{x,y}}`,
 *    `{phase:'step', scale}`, `{phase:'end'}` — anything else is an honest
 *    rejection, never a mutated window.
 *  - one effect at a time: a `begin` while a zampa resize is active is
 *    refused (the renderer guards too; main never fights itself).
 *  - the window shrinks/grows around the mouth `anchor` (normalized [0,1]
 *    fractions of the window): the anchor stays put on the desktop.
 *  - it restores the size the window had before the effect, and it never
 *    fights a user move or resize: if the window's bounds differ from what
 *    the effect last set (the user dragged or resized it), those bounds are
 *    adopted as the new base, and `end` restores THAT size at THAT position.
 */

/** Allowed scale range for a step payload. */
const MIN_SCALE = 0.2;
const MAX_SCALE = 1;

/** Minimum window size (px) — keep the window a real, clickable frame. */
const MIN_WIDTH = 100;
const MIN_HEIGHT = 100;

function finite(v) {
  return typeof v === 'number' && Number.isFinite(v);
}

/**
 * Validate a `pet:resize` payload. Returns `{ok:true, value}` with the
 * normalized fields, or `{ok:false, error}` naming the rejected field.
 */
function validateResizePayload(payload) {
  if (payload === null || typeof payload !== 'object' || Array.isArray(payload)) {
    return { ok: false, error: 'pet:resize expects a payload object' };
  }
  const phase = payload.phase;
  if (phase !== 'begin' && phase !== 'step' && phase !== 'end') {
    return { ok: false, error: 'pet:resize "phase" must be "begin", "step" or "end"' };
  }
  let anchor = { x: 0.5, y: 0.5 };
  if (payload.anchor !== undefined) {
    const a = payload.anchor;
    if (
      a === null ||
      typeof a !== 'object' ||
      !finite(a.x) ||
      !finite(a.y) ||
      a.x < 0 ||
      a.x > 1 ||
      a.y < 0 ||
      a.y > 1
    ) {
      return { ok: false, error: 'pet:resize "anchor" must be {x,y} in [0,1]' };
    }
    anchor = { x: a.x, y: a.y };
  }
  if (phase === 'step') {
    if (!finite(payload.scale) || payload.scale < MIN_SCALE || payload.scale > MAX_SCALE) {
      return {
        ok: false,
        error: `pet:resize "scale" must be a finite number in [${MIN_SCALE}, ${MAX_SCALE}]`,
      };
    }
    return { ok: true, value: { phase, scale: payload.scale, anchor } };
  }
  if (phase === 'begin' && payload.scale !== undefined) {
    return { ok: false, error: 'pet:resize "begin" carries no scale' };
  }
  if (phase === 'end' && payload.scale !== undefined) {
    return { ok: false, error: 'pet:resize "end" carries no scale' };
  }
  return { ok: true, value: { phase, scale: 1, anchor } };
}

function sameBounds(a, b) {
  return (
    a !== null &&
    b !== null &&
    a.x === b.x &&
    a.y === b.y &&
    a.width === b.width &&
    a.height === b.height
  );
}

function boundsFor(base, anchor, scale) {
  const width = Math.max(MIN_WIDTH, Math.round(base.width * scale));
  const height = Math.max(MIN_HEIGHT, Math.round(base.height * scale));
  const anchorX = base.x + base.width * anchor.x;
  const anchorY = base.y + base.height * anchor.y;
  return {
    x: Math.round(anchorX - width * anchor.x),
    y: Math.round(anchorY - height * anchor.y),
    width,
    height,
  };
}

/**
 * Create the resize controller over a window's bounds.
 * `getBounds()` reads the live window bounds; `setBounds(bounds)` writes
 * them. Both may throw (a destroyed window) — the controller reports the
 * failure as `{ok:false, error}` instead of throwing.
 */
function createResizeController({ getBounds, setBounds }) {
  let active = false;
  /** @type {{x:number,y:number,width:number,height:number}|null} */
  let base = null;
  /** @type {{x:number,y:number,width:number,height:number}|null} */
  let lastApplied = null;
  let anchor = { x: 0.5, y: 0.5 };

  const read = () => {
    const b = getBounds();
    return { x: b.x, y: b.y, width: b.width, height: b.height };
  };
  const write = (bounds) => {
    setBounds({
      x: Math.round(bounds.x),
      y: Math.round(bounds.y),
      width: Math.round(bounds.width),
      height: Math.round(bounds.height),
    });
    lastApplied = read();
    return { ...lastApplied };
  };
  /**
   * Adopt an external (user) move/resize as the new base: a move keeps the
   * pre-effect base size and shifts its position by the same delta; a resize
   * (a foreign size change) becomes the restore target itself. Never fights
   * the user.
   */
  const syncExternal = () => {
    const current = read();
    if (base === null || lastApplied === null || sameBounds(current, lastApplied)) {
      return base;
    }
    if (current.width === lastApplied.width && current.height === lastApplied.height) {
      // Moved only: carry the base (and its size) with the move.
      base = {
        x: base.x + (current.x - lastApplied.x),
        y: base.y + (current.y - lastApplied.y),
        width: base.width,
        height: base.height,
      };
    } else {
      // Resized (or resized and moved): adopt the user's new geometry.
      base = current;
    }
    lastApplied = current;
    return base;
  };

  const handle = (payload) => {
    const validated = validateResizePayload(payload);
    if (!validated.ok) return validated;
    const { phase, scale } = validated.value;
    try {
      if (phase === 'begin') {
        if (active) {
          return { ok: false, error: 'a pet resize is already active' };
        }
        base = read();
        lastApplied = base;
        anchor = validated.value.anchor;
        active = true;
        return { ok: true, bounds: { ...base } };
      }
      if (!active) {
        return { ok: false, error: `pet resize ${phase} without an active begin` };
      }
      const current = syncExternal();
      if (phase === 'step') {
        const next = boundsFor(current, anchor, scale);
        return { ok: true, bounds: write(next) };
      }
      // end: restore the base size at the base position (which adopts any
      // user move/resize made during the effect).
      const restored = write(current);
      active = false;
      base = null;
      lastApplied = null;
      return { ok: true, bounds: restored };
    } catch (err) {
      return { ok: false, error: err instanceof Error ? err.message : String(err) };
    }
  };

  return { handle, isActive: () => active };
}

module.exports = {
  validateResizePayload,
  createResizeController,
  boundsFor,
  MIN_SCALE,
  MAX_SCALE,
  MIN_WIDTH,
  MIN_HEIGHT,
};
