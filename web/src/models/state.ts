/**
 * The pure model-selector panel state (T4, S2).
 *
 * Pressing the model gadget on the rack opens a panel listing the
 * chat-capable models from GET /api/models, with the active one marked and
 * a press to select another (POST /api/model). Pure state — NO DOM, NO
 * fetch: the panel binds through `useReducer` and the network wiring lives
 * in ./client.ts.
 *
 * Invariants:
 * - Each open starts a fresh list fetch: no stale errors, and the last
 *   honest `active` id is kept so the pill keeps naming it while reloading.
 * - A failed catalogue is honest: the error is recorded and the list is
 *   cleared — an empty list is never rendered as "no models".
 * - A selection result only applies to the model that is actually busy (a
 *   late result never mutates the active mark), and a failure keeps the
 *   list and the previous active id.
 * - Closing resets the panel but keeps `active` for the rack pill.
 */
import type { ModelInfo } from './client.ts';

/** Full model panel state. */
export interface ModelsState {
  /** Whether the panel is open. */
  open: boolean;
  /** A catalogue fetch is in flight. */
  loading: boolean;
  /** A catalogue fetch has landed since the last load. */
  loaded: boolean;
  /** The chat-capable models of the last honest catalogue. */
  models: ModelInfo[];
  /** The effective active model id, or "" when the server default decides. */
  active: string;
  /** Honest catalogue failure, rendered in the panel instead of a list. */
  error: string | null;
  /** Honest selection failure (refused/unknown/not chat-capable). */
  actionError: string | null;
  /** The model with a selection in flight, if any. */
  busyId: string | null;
}

/** The rest pose: closed, nothing listed, no errors. */
export const initialModelsState: ModelsState = {
  open: false,
  loading: false,
  loaded: false,
  models: [],
  active: '',
  error: null,
  actionError: null,
  busyId: null,
};

/** Actions the panel can dispatch. */
export type ModelsAction =
  /** Open the panel and start a fresh catalogue fetch. */
  | { type: 'open' }
  /** Close the panel back to rest (the active id is kept for the pill). */
  | { type: 'close' }
  /** GET /api/models answered ok: the catalogue and the effective active id. */
  | { type: 'listLoaded'; models: ModelInfo[]; active: string }
  /** GET /api/models failed: record the honest error and clear the list. */
  | { type: 'listFailed'; error: string }
  /** A selection request for this listed model was started. */
  | { type: 'selectStarted'; id: string }
  /** POST /api/model answered ok: mark the returned active id. */
  | { type: 'selectSucceeded'; id: string; active: string }
  /** POST /api/model failed: record the honest error, keep the previous mark. */
  | { type: 'selectFailed'; id: string; error: string };

/** Pure reducer. Invalid or stale transitions return the state unchanged. */
export function modelsReducer(state: ModelsState, action: ModelsAction): ModelsState {
  switch (action.type) {
    case 'open':
      if (state.open) return state;
      return { ...initialModelsState, open: true, loading: true, active: state.active };
    case 'close':
      return state.open ? { ...initialModelsState, active: state.active } : state;
    case 'listLoaded':
      return {
        ...state,
        loading: false,
        loaded: true,
        models: action.models,
        active: action.active,
        error: null,
      };
    case 'listFailed':
      return {
        ...state,
        loading: false,
        loaded: false,
        models: [],
        error: action.error,
      };
    case 'selectStarted':
      if (!state.models.some((model) => model.id === action.id)) return state;
      return { ...state, busyId: action.id, actionError: null };
    case 'selectSucceeded':
      if (state.busyId !== action.id) return state;
      return { ...state, busyId: null, active: action.active, actionError: null };
    case 'selectFailed':
      if (state.busyId !== action.id) return state;
      return { ...state, busyId: null, actionError: action.error };
  }
}
