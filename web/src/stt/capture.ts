/**
 * Pure STT capture state machine (PIP-08 T1, S1/S4).
 *
 * The gadget press lifecycle — idle → listening → capturing → delivering →
 * idle | error — with NO DOM, NO fetch and NO mic, so every transition is
 * testable in isolation. The thin adapters (./mic.ts, ./client.ts) and the
 * App wiring dispatch these actions; the scene renders from this state.
 *
 * Invariants (PIP-08 T1, S4):
 * - A failure always lands in `error` with the failing component named —
 *   never a silent fallback, never fake text.
 * - Pressing the pill again from `error` returns to the exact rest state.
 * - `success` only applies while `delivering`; a late result can never
 *   fabricate a fresh capture.
 */

/** Lifecycle stage of the STT gadget. */
export type CaptureStatus = 'idle' | 'listening' | 'capturing' | 'delivering' | 'error';

/** The component that failed, named in the honest error message. */
export type CaptureComponent = 'mic' | 'stt';

/** Honest failure record: which component failed and why. */
export interface CaptureError {
  component: CaptureComponent;
  message: string;
}

/** Full capture state. */
export interface CaptureState {
  status: CaptureStatus;
  /** Failure record while in `error`; null at every other stage. */
  error: CaptureError | null;
}

/** The rest pose: nothing pending, nothing failed. */
export const initialCaptureState: CaptureState = {
  status: 'idle',
  error: null,
};

/**
 * In-flight delivery guard (PIP-08 T1, review R3-001): the App stamps a
 * token when a capture chain starts and compares it before dispatching
 * sttDelivered/sttFailed, so a result resolving after the shell was closed
 * (or after a new capture started) is ignored instead of re-opening the
 * shell the user just closed. Pure and DOM-free so the invariant is
 * testable in isolation.
 */
export interface DeliveryGuard {
  /** Stamp a new in-flight delivery; returns the token to compare later. */
  start(): number;
  /** True while the token is still the in-flight delivery. */
  isCurrent(token: number): boolean;
  /** Invalidate any in-flight delivery (shell close, return to rest). */
  invalidate(): void;
}

/** Create a fresh delivery guard. */
export function createDeliveryGuard(): DeliveryGuard {
  let generation = 0;
  return {
    start() {
      return ++generation;
    },
    isCurrent(token: number) {
      return token === generation;
    },
    invalidate() {
      generation++;
    },
  };
}

/** Actions the pill press and the adapters can dispatch. */
export type CaptureAction =
  /**
   * Pill press: idle → listening (start the mic); listening → capturing
   * (stop the mic, encode); error → idle (pressing again returns to rest).
   * Ignored while capturing or delivering.
   */
  | { type: 'press' }
  /** The encoded wav is being POSTed to /api/stt; only from capturing. */
  | { type: 'deliver' }
  /** The bridge answered `{"ok": true, ...}`; only from delivering. */
  | { type: 'success' }
  /** Any failure: mic denied/unavailable, transport error, ok:false. */
  | { type: 'failure'; component: CaptureComponent; message: string }
  /** Acknowledge and return to rest (shell close, or a fresh press). */
  | { type: 'reset' };

/**
 * Pure reducer. Unknown or invalid transitions return the state unchanged —
 * in particular `success` outside `delivering` is dropped so a late response
 * can never render as a fresh capture.
 */
export function captureReducer(state: CaptureState, action: CaptureAction): CaptureState {
  switch (action.type) {
    case 'press':
      switch (state.status) {
        case 'idle':
          return { status: 'listening', error: null };
        case 'listening':
          return { status: 'capturing', error: null };
        case 'error':
          // Pressing the pill again returns to rest (S4).
          return initialCaptureState;
        default:
          return state;
      }
    case 'deliver':
      return state.status === 'capturing' ? { status: 'delivering', error: null } : state;
    case 'success':
      return state.status === 'delivering' ? initialCaptureState : state;
    case 'failure':
      return {
        status: 'error',
        error: { component: action.component, message: action.message },
      };
    case 'reset':
      return state.status === 'idle' ? state : initialCaptureState;
  }
}
