/**
 * The "copy last response" gadget (PIP-10 T1, S3/S4).
 *
 * onPress copies the shell's last response to the clipboard. The pure part —
 * `copyLastResponse` — decides the honest outcome and is unit-tested; the DOM
 * clipboard adapter in App.tsx (`navigator.clipboard`) is thin and untested by
 * design. A clipboard that is unavailable or failing is an honest failure
 * naming the component (S4), never a fake success.
 */
import type { GadgetMount } from '../rack/registry.ts';

/**
 * The minimal clipboard surface the gadget needs. `navigator.clipboard`
 * satisfies this structurally; tests pass a fake.
 */
export interface Clipboard {
  writeText(text: string): Promise<void>;
}

/** The honest outcome of a copy attempt (S4): never a fake success. */
export type CopyOutcome = { ok: true } | { ok: false; error: string };

/** The slot id the copy gadget mounts under. */
export const COPY_GADGET_ID = 'copy';

/**
 * Copy `text` to the clipboard. Every failure path names the failing
 * component ("copy gadget") and keeps the underlying detail:
 * - no last response: nothing to copy is reported, never a silent no-op;
 * - clipboard unavailable: reported, nothing is written;
 * - clipboard write failing (rejecting or throwing): reported with detail.
 */
export async function copyLastResponse(
  text: string | null,
  clipboard: Clipboard | null,
): Promise<CopyOutcome> {
  if (text === null || text.length === 0) {
    return { ok: false, error: 'copy gadget: no last response to copy' };
  }
  if (clipboard === null) {
    return { ok: false, error: 'copy gadget: clipboard unavailable' };
  }
  try {
    await clipboard.writeText(text);
    return { ok: true };
  } catch (err) {
    const detail = err instanceof Error ? err.message : String(err);
    return { ok: false, error: `copy gadget: clipboard write failed: ${detail}` };
  }
}

/** Wiring the scene provides so the gadget stays pure and testable. */
export interface CopyGadgetOptions {
  /** The shell's last response, read at press time (null when there is none). */
  getLastResponse: () => string | null;
  /** Honest failure channel (S4): the shell renders the message. */
  reportFailure: (error: string) => void;
  /** The clipboard adapter, read at press time (null when unavailable). */
  getClipboard: () => Clipboard | null;
}

/**
 * Build the copy gadget mount for the rack slot contract. `onPress` copies
 * the last response and reports an honest failure when anything goes wrong;
 * it never throws and never fakes a success.
 */
export function createCopyGadget(options: CopyGadgetOptions): GadgetMount {
  return {
    id: COPY_GADGET_ID,
    label: 'COPY',
    icon: 'copy',
    onPress: async () => {
      const outcome = await copyLastResponse(
        options.getLastResponse(),
        options.getClipboard(),
      );
      if (!outcome.ok) options.reportFailure(outcome.error);
    },
  };
}