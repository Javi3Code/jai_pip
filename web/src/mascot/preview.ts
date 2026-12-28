/**
 * Deterministic visual-validation overrides — the additive URL query contract
 * that lets an automated browser render any named mascot state (and the
 * reduced-motion pose) without flaky manual clicks.
 *
 * Pure module: NO DOM, NO three.js. The app reads it once on boot from
 * `window.location.search`; with NO parameters it returns the neutral
 * overrides and the live app behaves exactly as before (off by default).
 * Documented in design/pip-mascot.md ("Visual validation overrides"):
 * - `pip-state=<state>` — one of the six named states (./state.ts); an
 *   unknown value is ignored (never guessed).
 * - `pip-reduced-motion=1|true|0|false` — force the reduced-motion pose on
 *   or off independent of the OS media query; any other value is ignored.
 */

import { MASCOT_STATES, type MascotState } from './state.ts';

export const PREVIEW_STATE_PARAM = 'pip-state';
export const PREVIEW_REDUCED_MOTION_PARAM = 'pip-reduced-motion';

/** Parsed overrides; null on an axis means "no override, follow the app". */
export interface PreviewOverrides {
  state: MascotState | null;
  reducedMotion: boolean | null;
}

/** The neutral overrides: nothing forced (the default, off). */
export const NO_PREVIEW_OVERRIDES: PreviewOverrides = {
  state: null,
  reducedMotion: null,
};

/**
 * Parse a query string (with or without the leading `?`) into preview
 * overrides. Pure and total: never throws, unknown states/values and unknown
 * parameters are ignored (null), so a typo can only fail to override — it
 * never fakes a state.
 */
export function parsePreviewQuery(search: string): PreviewOverrides {
  let params: URLSearchParams;
  try {
    params = new URLSearchParams(search);
  } catch {
    return { ...NO_PREVIEW_OVERRIDES };
  }
  const rawState = params.get(PREVIEW_STATE_PARAM);
  const state =
    rawState !== null && (MASCOT_STATES as readonly string[]).includes(rawState)
      ? (rawState as MascotState)
      : null;
  const rawReduced = params.get(PREVIEW_REDUCED_MOTION_PARAM);
  const reducedMotion =
    rawReduced === '1' || rawReduced === 'true'
      ? true
      : rawReduced === '0' || rawReduced === 'false'
        ? false
        : null;
  return { state, reducedMotion };
}

/** True when at least one axis is overridden. */
export function hasPreviewOverrides(overrides: PreviewOverrides): boolean {
  return overrides.state !== null || overrides.reducedMotion !== null;
}
