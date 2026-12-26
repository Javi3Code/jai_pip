/**
 * The session rack gadgets (B3/B4): the new-session "+" icon and the
 * active-sessions icon.
 *
 * Both mount on the rack's slot contract (./../rack/registry.ts, frozen API)
 * like every other gadget. The pure part — `resolveNewSession` — decides the
 * honest outcome of a mint and is unit-tested; the DOM wiring in App.tsx is
 * thin and untested by design (same split as the copy gadget). A mint that
 * fails or produces an invalid id is an honest failure naming the component,
 * never a fake adoption.
 */
import type { GadgetMount } from '../rack/registry.ts';
import { isValidSessionId } from '../session/id.ts';

/** The slot id the new-session gadget mounts under. */
export const NEW_SESSION_GADGET_ID = 'new-session';

/** The slot id the active-sessions gadget mounts under. */
export const SESSIONS_GADGET_ID = 'sessions';

/** The honest outcome of a new-session mint: never a fake adoption. */
export type NewSessionOutcome = { ok: true; id: string } | { ok: false; error: string };

/**
 * Mint a new session id and validate it through the client guard. Every
 * failure path names the failing component ("new session") and keeps the
 * underlying detail; a minted id that fails the guard is never adopted (the
 * server would reject it as a path traversal).
 */
export function resolveNewSession(mintId: () => string): NewSessionOutcome {
  let id: string;
  try {
    id = mintId();
  } catch (err) {
    const detail = err instanceof Error ? err.message : String(err);
    return { ok: false, error: `new session: id mint failed: ${detail}` };
  }
  if (!isValidSessionId(id)) {
    return { ok: false, error: 'new session: minted id is not a valid session id' };
  }
  return { ok: true, id };
}

/** Wiring the scene provides so the gadget stays pure and testable. */
export interface NewSessionGadgetOptions {
  /** The id generator, read at press time (defaults to crypto.randomUUID). */
  mintId: () => string;
  /** Adopt the minted id as the current session. */
  adopt: (id: string) => void;
  /** Honest failure channel: the shell renders the message. */
  reportFailure: (error: string) => void;
}

/**
 * Build the new-session ("+") gadget mount for the rack slot contract.
 * `onPress` mints a fresh session id and adopts it; an invalid or failing
 * mint reports an honest failure and never adopts.
 */
export function createNewSessionGadget(options: NewSessionGadgetOptions): GadgetMount {
  return {
    id: NEW_SESSION_GADGET_ID,
    label: 'New session',
    icon: 'plus',
    onPress: () => {
      const outcome = resolveNewSession(options.mintId);
      if (outcome.ok) {
        options.adopt(outcome.id);
      } else {
        options.reportFailure(outcome.error);
      }
    },
  };
}

/** Wiring the scene provides for the active-sessions gadget. */
export interface SessionsGadgetOptions {
  /** Open (or toggle) the session selector and refresh its list. */
  openSelector: () => void;
  /** Honest failure channel: the shell renders the message. */
  reportFailure: (error: string) => void;
}

/**
 * Build the active-sessions gadget mount for the rack slot contract.
 * `onPress` opens the simplified session selector; a throwing opener reports
 * an honest failure naming the component, never a silent no-op.
 */
export function createSessionsGadget(options: SessionsGadgetOptions): GadgetMount {
  return {
    id: SESSIONS_GADGET_ID,
    label: 'Sessions',
    icon: 'sessions',
    onPress: () => {
      try {
        options.openSelector();
      } catch (err) {
        const detail = err instanceof Error ? err.message : String(err);
        options.reportFailure(`sessions gadget: ${detail}`);
      }
    },
  };
}