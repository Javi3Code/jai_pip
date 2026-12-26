/**
 * The skins rack gadget (D3, S1): the palette switcher pill.
 *
 * Mounts on the rack's slot contract (./../rack/registry.ts, frozen API)
 * like every other gadget. The pure part — `nextUnlockedSkin` — decides the
 * honest cycle target and is unit-tested; the DOM wiring in App.tsx is thin
 * and untested by design (same split as the copy gadget). A press with
 * nothing to switch to, or a refused selection, is an honest failure naming
 * the component — never a fake switch.
 */
import type { GadgetMount } from '../rack/registry.ts';

/** The slot id the skins gadget mounts under. */
export const SKINS_GADGET_ID = 'skins';

/** The honest outcome of a skin selection (the meta session's own result). */
export type SkinSelectOutcome = { ok: true } | { ok: false; error: string };

/**
 * The next unlocked skin after `current` in `order` (wrapping). Returns null
 * when there is no OTHER unlocked skin to switch to — never a fabricated
 * target. Unknown ids in `unlocked` are ignored (they are not in `order`).
 * Pure.
 */
export function nextUnlockedSkin(
  current: string | null,
  unlocked: readonly string[],
  order: readonly string[],
): string | null {
  const candidates = order.filter((id) => unlocked.includes(id));
  if (candidates.length <= 1) return null;
  const index = current === null ? -1 : candidates.indexOf(current);
  const next = candidates[(index + 1) % candidates.length];
  return next === current ? null : next;
}

/** Wiring the scene provides so the gadget stays pure and testable. */
export interface SkinsGadgetOptions {
  /** The current selection + unlocked list, read at press time. */
  getSelection: () => { selected: string | null; unlocked: readonly string[] };
  /** The full skin order (table order), read at press time. */
  getOrder: () => readonly string[];
  /** Select the given skin; a refusal surfaces as an honest failure. */
  select: (id: string) => SkinSelectOutcome;
  /** Honest failure channel: the shell renders the message. */
  reportFailure: (error: string) => void;
}

/**
 * Build the skins gadget mount for the rack slot contract. `onPress` cycles
 * to the next unlocked skin; with nothing to switch to, or a refused
 * selection, it reports an honest failure — never a fake switch.
 */
export function createSkinsGadget(options: SkinsGadgetOptions): GadgetMount {
  return {
    id: SKINS_GADGET_ID,
    label: 'Skins',
    icon: 'palette',
    onPress: () => {
      const { selected, unlocked } = options.getSelection();
      const next = nextUnlockedSkin(selected, unlocked, options.getOrder());
      if (next === null) {
        options.reportFailure(
          'skins gadget: no other skins unlocked yet — earn achievements, keep a streak and complete quests to unlock more',
        );
        return;
      }
      const outcome = options.select(next);
      if (!outcome.ok) options.reportFailure(outcome.error);
    },
  };
}