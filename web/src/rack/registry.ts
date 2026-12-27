/**
 * The rack's extensible slot contract (frozen API).
 *
 * A gadget is anything that mounts on a slot and presses as one element
 * (design/pip-mascot.md, "Extensible slots"). This module is the slot
 * registry: pure state, NO DOM, NO React — the scene binds to it through
 * `useSyncExternalStore(subscribe, listGadgets)` so future gadgets mount
 * without core changes.
 *
 * Invariants:
 * - `listGadgets()` keeps stable registration order and returns a cached
 *   snapshot: the same array reference until the registry changes, which is
 *   what `useSyncExternalStore` requires. Callers must treat it as read-only.
 * - The unregister function returned by `registerGadget` is idempotent: a
 *   second call changes nothing and notifies nobody.
 * - `pressGadget` resolves after `onPress` completes; an unknown id resolves
 *   without throwing (a press can never crash the surface).
 * - `subscribe` listeners are notified on register and unregister only.
 * - Ids are NOT unique keys: registering a second mount with an existing id
 *   is additive (both are listed in order), `pressGadget` dispatches the
 *   first matching mount, and the unregister function removes EVERY mount
 *   with that id (pinned by registry.test.ts).
 */

/**
 * A gadget mounted on a rack slot. `icon` names the pill's visual (the scene
 * maps it to its icon markup); the union stays open for future gadgets.
 */
export interface GadgetMount {
  /** Stable slot identity used by `pressGadget`. */
  id: string;
  /** Human-readable pill label. */
  label: string;
  /** Icon the scene renders for this gadget. */
  icon?: 'speaker' | 'wave' | 'copy' | (string & {});
  /** The single press behaviour of the gadget. */
  onPress: () => void | Promise<void>;
  /** Optional active indicator state for the pill. */
  active?: boolean;
}

/** A registry change listener (no arguments; React binds it directly). */
export type GadgetListener = () => void;

// The cached snapshot: replaced (never mutated in place) on every change so
// `useSyncExternalStore` sees a stable reference between changes.
let gadgets: GadgetMount[] = [];
const listeners = new Set<GadgetListener>();

/** Notify a copy of the listener set so unsubscribing during a notify is safe. */
function notify(): void {
  for (const listener of [...listeners]) listener();
}

/**
 * Mount a gadget on a free slot. Returns the unregister function; calling it
 * removes exactly this gadget (by id) and is safe to call more than once.
 */
export function registerGadget(mount: GadgetMount): () => void {
  gadgets = [...gadgets, mount];
  notify();
  let unregistered = false;
  return () => {
    if (unregistered) return;
    unregistered = true;
    const next = gadgets.filter((gadget) => gadget.id !== mount.id);
    if (next.length !== gadgets.length) {
      gadgets = next;
      notify();
    }
  };
}

/**
 * The registered gadgets in stable registration order. The returned array is
 * a cached snapshot — the same reference until the registry changes — and
 * must be treated as read-only.
 */
export function listGadgets(): GadgetMount[] {
  return gadgets;
}

/**
 * Press the gadget with this id: resolves after `onPress` completes. An
 * unknown id resolves without throwing — a press can never crash the surface.
 */
export async function pressGadget(id: string): Promise<void> {
  const mount = gadgets.find((gadget) => gadget.id === id);
  if (!mount) return;
  await mount.onPress();
}

/**
 * Subscribe to registry changes (register/unregister). Returns the
 * unsubscribe function. React binds this via `useSyncExternalStore`.
 */
export function subscribe(listener: GadgetListener): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}