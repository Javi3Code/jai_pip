/**
 * The pure session-selector state machine (B4/B5).
 *
 * Pressing the active-sessions icon opens a simplified selector listing the
 * durable sessions (GET /api/sessions) with their current state; a completed
 * session can be continued (adopted as current) or discarded (its residues
 * deleted via POST /api/sessions/discard). Pure state — NO DOM, NO fetch:
 * the scene binds to it through `useReducer` and the network wiring lives in
 * ./client.ts.
 *
 * Invariants:
 * - Each open re-lists from scratch: no stale sessions, no stale errors.
 * - A failed list is honest: the error is recorded and the (possibly stale)
 *   list is cleared — never a fabricated list.
 * - A late list result never reopens a closed selector.
 * - Discard actions only apply to a session that is actually in flight
 *   (busy): a success removes exactly that session, a failure records the
 *   honest error (e.g. 409 "cancel it first") and keeps it listed.
 */
import type { SessionSummary } from './client.ts';

/** Full selector state. */
export interface SelectorState {
  /** Whether the selector panel is open. */
  open: boolean;
  /** A list fetch is in flight. */
  loading: boolean;
  /** Whether a successful list has landed since the last open (the count badge). */
  loaded: boolean;
  /** The listed sessions, most recently active first. */
  sessions: SessionSummary[];
  /** Honest list-fetch failure, rendered in the selector. */
  error: string | null;
  /** Honest action failure (e.g. a refused discard), rendered in the selector. */
  actionError: string | null;
  /** The session with a discard in flight, if any. */
  busyId: string | null;
}

/** The rest pose: closed, nothing listed, no errors. */
export const initialSelectorState: SelectorState = {
  open: false,
  loading: false,
  loaded: false,
  sessions: [],
  error: null,
  actionError: null,
  busyId: null,
};

/** Actions the scene can dispatch to the selector. */
export type SelectorAction =
  /** Open the selector and start a fresh list fetch. */
  | { type: 'open' }
  /** Close the selector back to rest. */
  | { type: 'close' }
  /** The list fetch answered `{"ok": true, "sessions": [...], "exitCode": 0}`. */
  | { type: 'listLoaded'; sessions: SessionSummary[] }
  /** The list fetch failed: record the honest error, clear the list. */
  | { type: 'listFailed'; error: string }
  /** A discard request for this session was started. */
  | { type: 'discardStarted'; id: string }
  /** The discard answered `{"ok": true, "exitCode": 0}`: remove the session. */
  | { type: 'discardSucceeded'; id: string }
  /** The discard failed: record the honest error, keep the session listed. */
  | { type: 'discardFailed'; id: string; error: string };

/**
 * Pure reducer. Unknown or invalid transitions return the state unchanged —
 * in particular a discard result for a session that is not busy is dropped
 * (a late result can never mutate the list) and a late list result never
 * reopens a closed selector.
 */
export function selectorReducer(state: SelectorState, action: SelectorAction): SelectorState {
  switch (action.type) {
    case 'open':
      // Each open re-lists from scratch: no stale sessions or errors.
      return state.open ? state : { ...initialSelectorState, open: true, loading: true };
    case 'close':
      return state.open ? initialSelectorState : state;
    case 'listLoaded':
      return { ...state, loading: false, loaded: true, sessions: action.sessions, error: null };
    case 'listFailed':
      // Honest failure: the error is recorded and stale sessions are cleared
      // — never a fabricated list rendered as current.
      return { ...state, loading: false, loaded: false, sessions: [], error: action.error };
    case 'discardStarted':
      if (!state.sessions.some((session) => session.id === action.id)) return state;
      return { ...state, busyId: action.id };
    case 'discardSucceeded':
      if (state.busyId !== action.id) return state;
      return {
        ...state,
        busyId: null,
        sessions: state.sessions.filter((session) => session.id !== action.id),
      };
    case 'discardFailed':
      if (state.busyId !== action.id) return state;
      return { ...state, busyId: null, actionError: action.error };
  }
}