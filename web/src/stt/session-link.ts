/**
 * The session-aware STT (headphones) linkage (S4/B6).
 *
 * The headphones (cascos) ARE the STT gadget, and they are linked to getting
 * and creating sessions: the captured transcript is delivered into the
 * CURRENT session's draft, and when no session is held the voice input starts
 * a fresh one («todo vinculado también a los cascos ... para sacar las
 * sesiones»). This module owns the pure decisions of that linkage — which
 * session a transcript lands in, and the session-linked state the headphones
 * surface — with NO DOM, NO fetch and NO mic, so every branch is testable in
 * isolation. The thin adapters (./mic.ts, ./client.ts) and the App wiring
 * dispatch the results; the scene renders from them.
 *
 * Invariants (the honesty invariant is load-bearing):
 * - A held session is reused as-is; the minter is never called over it.
 * - With no session held, a fresh id is minted and validated through the
 *   client guard (./../session/id.ts) before it is adopted — a mint that
 *   fails or produces an invalid id is an honest failure naming the component,
 *   never a fake session and never a fabricated transcript.
 * - The session-linked state never relabels: a held session is never shown as
 *   "no session" and vice versa.
 */
import { isValidSessionId } from '../session/id.ts';

/**
 * The honest outcome of resolving the session an STT transcript lands in.
 * `created` is true when the resolution minted a fresh session (voice started
 * one because none was held) and false when it reused the held session.
 */
export type VoiceSessionOutcome =
  | { ok: true; sessionId: string; created: boolean }
  | { ok: false; error: string };

/**
 * Resolve the session an STT transcript should land in. When a session is
 * already held it is reused (`created: false`) — the minter is never called.
 * When none is held, a fresh id is minted and validated through the client
 * guard so the voice input starts a real session (`created: true`). Every
 * failure path names the failing component ("voice session") and keeps the
 * underlying detail; a minted id that fails the guard is never adopted (the
 * server would reject it as a path traversal).
 */
export function resolveVoiceSession(
  currentId: string | null,
  mintId: () => string,
): VoiceSessionOutcome {
  if (currentId !== null) {
    // A session is held: the transcript lands in its draft, contexts never mix.
    return { ok: true, sessionId: currentId, created: false };
  }
  // No session held: the voice input starts a fresh one (S4).
  let id: string;
  try {
    id = mintId();
  } catch (err) {
    const detail = err instanceof Error ? err.message : String(err);
    return { ok: false, error: `voice session: id mint failed: ${detail}` };
  }
  if (!isValidSessionId(id)) {
    return { ok: false, error: 'voice session: minted id is not a valid session id' };
  }
  return { ok: true, sessionId: id, created: true };
}

/**
 * The session-linked state of the headphones (STT) gadget: whether the voice
 * input is tied to a session, and the accessible label that says so. The
 * capture lifecycle (listening / capturing / delivering / error) is owned by
 * ./capture.ts and stays honest on its own; this maps the held session to the
 * gadget's visible/accessible session state so the voice input is visibly tied
 * to the session model (S4). It never relabels a held session as none.
 */
export interface VoiceSessionLink {
  /** Whether a session is held (the voice input feeds a real session). */
  sessionHeld: boolean;
  /** The accessible label reflecting the session linkage. */
  label: string;
}

/**
 * Build the session-linked state for the headphones gadget from the held
 * session id (null when none is held). The label is honest in both states:
 * with no session it says speaking starts one; with a session it says the
 * voice input is linked to the current session.
 */
export function voiceSessionLink(currentId: string | null): VoiceSessionLink {
  if (currentId === null) {
    return {
      sessionHeld: false,
      label: 'STT capture — no session held; speaking starts one',
    };
  }
  return {
    sessionHeld: true,
    label: 'STT capture — linked to the current session',
  };
}