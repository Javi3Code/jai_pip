/**
 * Pure TTS speaking-state machine (PIP-09 T1, S1/S2).
 *
 * Owns the two orthogonal axes of the speak mode — the TTS toggle (`mode`)
 * and the utterance lifecycle (`phase`) — with NO DOM, NO fetch and NO
 * audio device, so every transition is testable in isolation. The scene and
 * the gadget render from this state; the network/playback wiring lives in
 * ./client.ts and ./player.ts.
 *
 * Invariants:
 * - `speaking` only exists while TTS mode is on; toggling off always returns
 *   to `idle` and clears the utterance (the App stops the audio alongside).
 * - `beginSpeaking` requires a positive finite duration — a rhythm is never
 *   faked for audio whose duration is unknown.
 * - A new utterance replaces one in flight (the App stops the previous
 *   playback before starting the next).
 */

/** TTS toggle: off = responses render silently, on = responses are spoken. */
export type TtsMode = 'off' | 'on';

/** Utterance lifecycle: idle at rest, speaking while a response plays. */
export type SpeakingPhase = 'idle' | 'speaking';

/** Full speaking state. */
export interface SpeakingState {
  /** Current TTS toggle position. */
  mode: TtsMode;
  /** Current utterance lifecycle stage. */
  phase: SpeakingPhase;
  /** Audio duration of the current utterance in ms (null when idle). */
  durationMs: number | null;
  /** performance.now() timestamp when the current utterance started. */
  startedAtMs: number | null;
}

/** The rest pose: TTS off, idle, no utterance. */
export const initialSpeakingState: SpeakingState = {
  mode: 'off',
  phase: 'idle',
  durationMs: null,
  startedAtMs: null,
};

/** Actions the gadget and the scene can dispatch. */
export type SpeakingAction =
  /** Gadget press: switch speak mode; turning off stops any utterance. */
  | { type: 'toggleMode' }
  /**
   * Audio started playing: enter `speaking` with the utterance duration and
   * start timestamp. Ignored while the mode is off or the duration is not a
   * positive finite number (never a fake rhythm). Replaces an utterance in
   * flight.
   */
  | { type: 'beginSpeaking'; durationMs: number; startedAtMs: number }
  /** Playback ended naturally: back to idle, mode kept. */
  | { type: 'endSpeaking' }
  /** Explicit stop (e.g. a new utterance): back to idle, mode kept. */
  | { type: 'stopSpeaking' };

/**
 * Pure reducer. Unknown or invalid transitions return the state unchanged —
 * in particular, speech never starts while the mode is off, and a late
 * utterance event cannot resurrect a stopped one.
 */
export function speakingReducer(
  state: SpeakingState,
  action: SpeakingAction,
): SpeakingState {
  switch (action.type) {
    case 'toggleMode':
      return state.mode === 'off'
        ? { ...state, mode: 'on' }
        : { ...initialSpeakingState, mode: 'off' };
    case 'beginSpeaking':
      if (state.mode !== 'on') return state;
      if (!Number.isFinite(action.durationMs) || action.durationMs <= 0) return state;
      return {
        mode: 'on',
        phase: 'speaking',
        durationMs: action.durationMs,
        startedAtMs: action.startedAtMs,
      };
    case 'endSpeaking':
    case 'stopSpeaking':
      return state.phase === 'speaking'
        ? { ...state, phase: 'idle', durationMs: null, startedAtMs: null }
        : state;
  }
}