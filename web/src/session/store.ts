import { isValidSessionId } from './id.ts';

/**
 * The pure client-side session store (B3/B7).
 *
 * The UI holds/adopts the CURRENT session id and sends it with every prompt
 * (`{"prompt","session"}` to POST /api/prompt). Sessions are independent —
 * switching sessions never mixes context — and each session keeps its own
 * draft so typing in one session is not lost when switching. Pure state: NO
 * DOM, NO fetch; the scene binds to it through `useReducer` and the network
 * wiring lives in ./client.ts.
 *
 * Invariants:
 * - The store never holds an invalid session id: `newSession`/`adoptSession`
 *   reject ids that fail the client guard (./id.ts) and change nothing.
 * - Drafts are keyed by session id; the draft typed while no session is held
 *   lives under the empty-string key and is never inherited by a new session.
 * - Discarding a session deletes its draft (the client half of the server's
 *   residue deletion); discarding the current session falls back to no
 *   session, keeping whatever the no-session draft was.
 */

/** The draft key used while no session is held (the empty-string key). */
const NO_SESSION_KEY = '';

/** Full session-store state. */
export interface SessionStoreState {
  /** The session id currently held by the UI, or null when none is held. */
  currentId: string | null;
  /** Per-session drafts, keyed by session id (the no-session draft under ''). */
  drafts: Readonly<Record<string, string>>;
}

/** The rest pose: no session held, no drafts. */
export const initialSessionState: SessionStoreState = {
  currentId: null,
  drafts: {},
};

/** Actions the scene can dispatch to the session store. */
export type SessionStoreAction =
  /** Adopt a freshly minted id as the current session (the "+" icon). */
  | { type: 'newSession'; id: string }
  /** Adopt an existing session id as the current one (continue). */
  | { type: 'adoptSession'; id: string }
  /**
   * Adopt a server-minted session id (E1-b) with the draft that was sent:
   * the UI held no session, a prompt run returned one (the additive
   * "session" field), and the run's session becomes current so the user can
   * cancel/continue/discard it. The draft typed while no session was held
   * moves to the adopted session.
   */
  | { type: 'adoptServerSession'; id: string; draft: string }
  /** Set the draft of the CURRENT session (the no-session draft when none). */
  | { type: 'draft'; text: string }
  /** Forget a session and its draft (its residues were discarded). */
  | { type: 'discardSession'; id: string };

/** The draft key the given state's current session maps to. */
function draftKey(state: SessionStoreState): string {
  return state.currentId ?? NO_SESSION_KEY;
}

/** The draft of the current session ('' when the session has no draft). */
export function currentDraft(state: SessionStoreState): string {
  return state.drafts[draftKey(state)] ?? '';
}

/**
 * Pure reducer. Unknown or invalid transitions return the state unchanged —
 * in particular an invalid session id (the guard in ./id.ts) is never
 * adopted, so the store can never hold an id the server would reject as a
 * path traversal.
 */
export function sessionReducer(state: SessionStoreState, action: SessionStoreAction): SessionStoreState {
  switch (action.type) {
    case 'newSession':
    case 'adoptSession': {
      if (!isValidSessionId(action.id)) return state;
      if (state.currentId === action.id) return state;
      return { ...state, currentId: action.id };
    }
    case 'adoptServerSession': {
      // Only a real, valid returned id is adopted (the guard in ./id.ts);
      // a held session is never swapped out from under the UI — the server
      // echoes the client's id when one was sent, so adoption only happens
      // while no session is held.
      if (!isValidSessionId(action.id)) return state;
      if (state.currentId === action.id) return state;
      if (state.currentId !== null) return state;
      const drafts = { ...state.drafts, [action.id]: action.draft };
      // The draft typed while no session was held moves to the adopted
      // session — it is not left behind under the no-session key.
      delete drafts[NO_SESSION_KEY];
      return { ...state, currentId: action.id, drafts };
    }
    case 'draft': {
      const key = draftKey(state);
      if (state.drafts[key] === action.text) return state;
      return { ...state, drafts: { ...state.drafts, [key]: action.text } };
    }
    case 'discardSession': {
      const hadDraft = action.id in state.drafts;
      const wasCurrent = state.currentId === action.id;
      if (!hadDraft && !wasCurrent) return state;
      const drafts = { ...state.drafts };
      delete drafts[action.id];
      return { currentId: wasCurrent ? null : state.currentId, drafts };
    }
  }
}