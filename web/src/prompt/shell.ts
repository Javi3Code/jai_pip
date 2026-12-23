/**
 * Pure prompt-shell state (PIP-07 T1, S1/S2/S4).
 *
 * The shell is the mouth opening wide with a floating glassy prompt bar that
 * takes the text (design/pip-mascot.md, visual contract). This module owns
 * the state machine — open/closed, draft text, and the submit lifecycle
 * (idle → submitting → done | error) — with NO DOM, NO fetch and NO three.js,
 * so every transition is testable in isolation. The scene and the overlay
 * render from this state; the network wiring lives in ./submit.ts.
 *
 * Invariants:
 * - Closing the shell always returns to the exact rest pose (initial state).
 * - A submit lifecycle only exists while the shell is open and submitting;
 *   results arriving outside `submitting` are ignored (never a fake result).
 * - `submit` requires a non-blank draft; empty prompts are never sent.
 */

/** Submit lifecycle of the prompt bar. */
export type SubmitStatus = 'idle' | 'submitting' | 'done' | 'error';

/** Full shell state. */
export interface ShellState {
  /** Whether the prompt shell (mouth wide open + glassy bar) is visible. */
  open: boolean;
  /** Current draft text in the bar. */
  draft: string;
  /** Submit lifecycle stage. */
  status: SubmitStatus;
  /** Response text rendered after a successful submit. */
  response: string | null;
  /** Honest error message rendered after a failed submit. */
  error: string | null;
  /**
   * Honest TTS failure message (PIP-09 T1, S4): speech is additive, so a
   * failed synthesis is reported here while the response text still renders
   * silently. Null unless a speech attempt failed for the current response.
   */
  speechError: string | null;
  /**
   * Honest gadget failure message (PIP-10 T1, S4): a failing gadget action
   * (e.g. the copy gadget) reports here, naming the failing component.
   * Applies only while the shell is open and is cleared on a new submit.
   * Null unless a gadget action failed for the current shell session.
   */
  gadgetError: string | null;
  /** Exit code reported with the result (0 on success). */
  exitCode: number | null;
}

/** The rest pose: shell closed, no draft, nothing submitted. */
export const initialShellState: ShellState = {
  open: false,
  draft: '',
  status: 'idle',
  response: null,
  error: null,
  speechError: null,
  gadgetError: null,
  exitCode: null,
};

/** Actions the scene and the bar can dispatch. */
export type ShellAction =
  /** Eye press: open when closed, close (back to rest) when open. */
  | { type: 'toggle' }
  | { type: 'open' }
  | { type: 'close' }
  | { type: 'draft'; text: string }
  /** Begin a submit; ignored unless open with a non-blank draft. */
  | { type: 'submit' }
  /** Server answered `{"ok": true, "response": ..., "exitCode": 0}`. */
  | { type: 'submitSuccess'; response: string; exitCode: number }
  /** Server answered `{"ok": false, "error": ..., "exitCode": n}`. */
  | { type: 'submitFailure'; error: string; exitCode: number }
  /**
   * TTS synthesis failed for the rendered response (PIP-09 T1, S4): record
   * the honest error naming the failing component; the response text keeps
   * rendering silently. Ignored unless the shell is open with a rendered
   * response, so a late failure can never reopen or fake anything.
   */
  | { type: 'ttsFailed'; error: string }
  /**
   * A gadget action failed (PIP-10 T1, S4): record the honest error naming
   * the failing component (e.g. the copy gadget). Applies only while the
   * shell is open, so a late failure can never reopen or fake anything; a
   * new submit clears it and closing returns to rest.
   */
  | { type: 'gadgetFailed'; error: string }
  /**
   * STT delivered a transcript (PIP-08 T1): open the shell with the
   * transcript as the draft. An empty transcript still opens the shell with
   * an empty draft — the bridge stays honest, the shell decides meaning.
   */
  | { type: 'sttDelivered'; text: string }
  /**
   * STT capture failed (PIP-08 T1, S4): open the shell with the honest
   * error message naming the failing component; never fake text.
   */
  | { type: 'sttFailed'; error: string; exitCode: number };

/** True when the draft can actually be submitted (open + non-blank). */
export function canSubmit(state: ShellState): boolean {
  return state.open && state.draft.trim().length > 0;
}

/**
 * Pure reducer. Unknown or invalid transitions return the state unchanged —
 * in particular, results arriving while not `submitting` are dropped so a
 * late response can never render as a fresh result.
 */
export function shellReducer(state: ShellState, action: ShellAction): ShellState {
  switch (action.type) {
    case 'toggle':
      return state.open ? initialShellState : { ...initialShellState, open: true };
    case 'open':
      return state.open ? state : { ...initialShellState, open: true };
    case 'close':
      return state.open ? initialShellState : state;
    case 'draft':
      return { ...state, draft: action.text };
    case 'submit':
      return canSubmit(state) && state.status !== 'submitting'
        ? { ...state, status: 'submitting', response: null, error: null, speechError: null, gadgetError: null, exitCode: null }
        : state;
    case 'submitSuccess':
      return state.status === 'submitting'
        ? { ...state, status: 'done', response: action.response, error: null, speechError: null, exitCode: action.exitCode }
        : state;
    case 'submitFailure':
      return state.status === 'submitting'
        ? { ...state, status: 'error', response: null, error: action.error, speechError: null, exitCode: action.exitCode }
        : state;
    case 'ttsFailed':
      return state.open && state.status === 'done'
        ? { ...state, speechError: action.error }
        : state;
    case 'gadgetFailed':
      // Honest gadget failure (S4): applies only while the shell is open.
      return state.open ? { ...state, gadgetError: action.error } : state;
    case 'sttDelivered':
      // Always opens fresh with the transcript as the draft, even when empty.
      return { ...initialShellState, open: true, draft: action.text };
    case 'sttFailed':
      return {
        ...initialShellState,
        open: true,
        status: 'error',
        error: action.error,
        exitCode: action.exitCode,
      };
  }
}
