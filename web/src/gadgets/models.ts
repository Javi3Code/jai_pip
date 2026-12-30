/**
 * The model-selector rack gadget (T4, S2): the pill on the robot's rack that
 * opens the chat-capable model panel.
 *
 * Mounts on the rack's slot contract (./../rack/registry.ts, frozen API)
 * like every other gadget (sessions, skins). The pure parts — the pill label
 * and the press wiring — are unit-tested; the DOM panel in App.tsx is thin
 * and untested by design (same split as the sessions/skins gadgets). A
 * throwing opener is an honest failure naming the component, never a silent
 * no-op.
 */
import type { GadgetMount } from '../rack/registry.ts';

/** The slot id the model selector gadget mounts under. */
export const MODELS_GADGET_ID = 'models';

/**
 * What the pill shows for the effective active model: the id itself, or
 * "default" when the server default decides (`active === ""`, the contract's
 * empty-active case) — never a fabricated model id.
 */
export function modelPillLabel(active: string): string {
  const trimmed = active.trim();
  return trimmed.length > 0 ? trimmed : 'default';
}

/** Wiring the scene provides for the model selector gadget. */
export interface ModelsGadgetOptions {
  /** Open (or toggle) the model panel and refresh its catalogue. */
  openPanel: () => void;
  /** Honest failure channel: the rack status region renders the message. */
  reportFailure: (error: string) => void;
}

/**
 * Build the model selector gadget mount for the rack slot contract.
 * `onPress` opens the panel; a throwing opener reports an honest failure
 * naming the component.
 */
export function createModelsGadget(options: ModelsGadgetOptions): GadgetMount {
  return {
    id: MODELS_GADGET_ID,
    label: 'Model',
    icon: 'chip',
    onPress: () => {
      try {
        options.openPanel();
      } catch (err) {
        const detail = err instanceof Error ? err.message : String(err);
        options.reportFailure(`models gadget: ${detail}`);
      }
    },
  };
}
