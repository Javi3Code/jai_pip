/**
 * Deterministic visual-validation overrides — the additive URL query contract
 * that lets an automated browser render any named mascot state (and the
 * reduced-motion pose, a skin and an evolution stage) without flaky manual
 * clicks.
 *
 * Pure module: NO DOM, NO three.js. The app reads it once on boot from
 * `window.location.search`; with NO parameters it returns the neutral
 * overrides and the live app behaves exactly as before (off by default).
 * Documented in design/pip-mascot.md ("Visual validation overrides"):
 * - `pip-state=<state>` — one of the six named states (./state.ts);
 * - `pip-reduced-motion=1|true|0|false` — force the reduced-motion pose on
 *   or off independent of the OS media query;
 * - `pip-skin=<skin id>` — one of SKINS.ids (./contract.ts);
 * - `pip-evolution=<stage id>` — one of EVOLUTION.names (./contract.ts).
 * An unknown value is ignored (never guessed) — a typo can only fail to
 * override, it never fakes a state, skin or form.
 */

import { EVOLUTION, SKINS } from './contract.ts';
import { MASCOT_STATES, type MascotState } from './state.ts';

export const PREVIEW_STATE_PARAM = 'pip-state';
export const PREVIEW_REDUCED_MOTION_PARAM = 'pip-reduced-motion';
export const PREVIEW_SKIN_PARAM = 'pip-skin';
export const PREVIEW_EVOLUTION_PARAM = 'pip-evolution';

/** Parsed overrides; null on an axis means "no override, follow the app". */
export interface PreviewOverrides {
  state: MascotState | null;
  reducedMotion: boolean | null;
  skin: string | null;
  evolution: string | null;
}

/** The neutral overrides: nothing forced (the default, off). */
export const NO_PREVIEW_OVERRIDES: PreviewOverrides = {
  state: null,
  reducedMotion: null,
  skin: null,
  evolution: null,
};

/** Pick `value` when it is in `allowed`, else null (never guess). */
function pick(value: string | null, allowed: readonly string[]): string | null {
  return value !== null && allowed.includes(value) ? value : null;
}

/**
 * Parse a query string (with or without the leading `?`) into preview
 * overrides. Pure and total: never throws, unknown states/values and unknown
 * parameters are ignored (null).
 */
export function parsePreviewQuery(search: string): PreviewOverrides {
  let params: URLSearchParams;
  try {
    params = new URLSearchParams(search);
  } catch {
    return { ...NO_PREVIEW_OVERRIDES };
  }
  const state = pick(params.get(PREVIEW_STATE_PARAM), MASCOT_STATES as readonly string[]);
  const rawReduced = params.get(PREVIEW_REDUCED_MOTION_PARAM);
  const reducedMotion =
    rawReduced === '1' || rawReduced === 'true'
      ? true
      : rawReduced === '0' || rawReduced === 'false'
        ? false
        : null;
  return {
    state: state as MascotState | null,
    reducedMotion,
    skin: pick(params.get(PREVIEW_SKIN_PARAM), SKINS.ids as readonly string[]),
    evolution: pick(params.get(PREVIEW_EVOLUTION_PARAM), EVOLUTION.names as readonly string[]),
  };
}

/** True when at least one axis is overridden. */
export function hasPreviewOverrides(overrides: PreviewOverrides): boolean {
  return (
    overrides.state !== null ||
    overrides.reducedMotion !== null ||
    overrides.skin !== null ||
    overrides.evolution !== null
  );
}
