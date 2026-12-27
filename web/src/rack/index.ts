/**
 * The public PIP gadget SDK — the rack slot contract (frozen API).
 *
 * A gadget is anything that mounts on a rack slot and presses as one element
 * (design/pip-mascot.md, "Extensible slots"). This entry point is the ONLY
 * surface a third party needs: register a `GadgetMount`, and the scene
 * renders it as a pill and presses it — a gadget with a new, unknown id
 * renders through the generic path (label, icon glyph with a generic
 * fallback, active indicator, press) with NO change to PIP's core (App.tsx).
 *
 * The contract extends ADDITIVELY ONLY (frozen API): existing fields, ids
 * and behaviours never change; new capabilities arrive as new additive
 * exports or optional mount fields. The full contract, the error contract
 * (`reportFailure`/`gadgetFailed`), the active indicator and the
 * duplicate-id behaviour are documented in ./SDK.md next to this file.
 *
 * Minimal third-party example:
 *
 * ```ts
 * import { registerGadget, SDK_VERSION } from './rack/index.ts';
 *
 * const unregister = registerGadget({
 *   id: 'weather',            // any stable slot id, new ids included
 *   label: 'Weather',
 *   icon: 'cloud',            // unknown icons render the generic fallback
 *   active: false,            // optional active indicator state
 *   onPress: async () => {
 *     // do the thing; report honest failures via the shell channel,
 *     // never throw (a press can never crash the surface).
 *   },
 * });
 * ```
 */

import {
  registerGadget,
  listGadgets,
  pressGadget,
  subscribe,
} from './registry.ts';

export { registerGadget, listGadgets, pressGadget, subscribe };
export type { GadgetMount, GadgetListener } from './registry.ts';

export {
  genericPillDescriptor,
  resolveGenericIconGlyph,
  GENERIC_ICON_FALLBACK,
} from './genericPill.ts';
export type { GenericPillDescriptor } from './genericPill.ts';

/**
 * The version of the public gadget SDK surface. Bumped only for additive
 * changes (frozen API); consumers may pin against it.
 */
export const SDK_VERSION = '1.0.0';