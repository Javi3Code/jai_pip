/**
 * PIP named mascot states — the pure module behind the state table in
 * `design/pip-mascot.md` ("State table").
 *
 * Pure module: NO three.js, NO DOM, no side effects (same pattern as
 * ./physics.ts, ./gaze.ts, ./eat.ts). `deriveMascotState` maps the real
 * runtime signals to the six named contract states; `MASCOT_POSES` is the
 * per-state render pose table the scene applies. Honesty: the state is
 * DERIVED from real signals — nothing invents a state the app is not in.
 */

/** The six named states of the contract state table. */
export type MascotState =
  | 'idle'
  | 'focused'
  | 'prompt-open'
  | 'listening'
  | 'speaking'
  | 'error';

/** Every named state, in the contract table order. */
export const MASCOT_STATES: readonly MascotState[] = [
  'idle',
  'focused',
  'prompt-open',
  'listening',
  'speaking',
  'error',
] as const;

/** The real runtime signals the state is derived from. */
export interface MascotStateInput {
  /** The prompt panel beside the ball is open. */
  panelOpen: boolean;
  /** The agent is working on a task (a submit is in flight). */
  working: boolean;
  /** An honest failure is being reported (capture or provider/loop). */
  failing: boolean;
  /** The STT gadget is capturing speech. */
  listening: boolean;
  /** A TTS utterance is playing. */
  speaking: boolean;
}

/**
 * Derive the named state from the runtime signals. Precedence:
 * `error` > `listening` > `speaking` > `focused` > `prompt-open` > `idle`.
 * A failure always surfaces; `focused` (the agent working) wins over the
 * open panel it was submitted from; otherwise an open panel is `prompt-open`
 * and rest is `idle`.
 */
export function deriveMascotState(input: MascotStateInput): MascotState {
  if (input.failing) return 'error';
  if (input.listening) return 'listening';
  if (input.speaking) return 'speaking';
  if (input.working) return 'focused';
  if (input.panelOpen) return 'prompt-open';
  return 'idle';
}

/** The render pose for one named state (multipliers / scene amounts). */
export interface MascotPose {
  /** Eye pill widen multiplier (1 = contract pill; 1.22 = prompt-open). */
  eyeWiden: number;
  /** Eye vertical relax multiplier (1 = full pill; < 1 relaxed). */
  eyeRelax: number;
  /** Mouth scale target when neither eating nor speaking (1 = smile). */
  mouthOpen: number;
  /** The two idle energy ticks float (contract: hidden in `focused`). */
  ticksVisible: boolean;
  /** Breathing amplitude multiplier (1 = full rest breath). */
  breathScale: number;
  /** Forward lean in radians toward the work (0 = upright). */
  lean: number;
  /** Eyes hold in place instead of drifting / following the pointer. */
  steadyGaze: boolean;
  /** Mic capsule bar glow multiplier (listening brightens it). */
  micBoost: number;
  /** Accent glow multiplier ("eyes steady and bright" in `focused`). */
  glow: number;
  /** Mouth curve cap: +1 smile, 0 flat, -1 frown (`error` reads concerned). */
  mouthCurve: number;
  /** Warning accents: amber shift + warning glyph in the visor (`error`). */
  warn: boolean;
}

const pose = (
  eyeWiden: number,
  eyeRelax: number,
  mouthOpen: number,
  ticksVisible: boolean,
  breathScale: number,
  lean: number,
  steadyGaze: boolean,
  micBoost: number,
  glow: number,
  mouthCurve: number,
  warn: boolean,
): MascotPose => ({
  eyeWiden,
  eyeRelax,
  mouthOpen,
  ticksVisible,
  breathScale,
  lean,
  steadyGaze,
  micBoost,
  glow,
  mouthCurve,
  warn,
});

/**
 * The per-state pose table (design/pip-mascot.md, state table): idle rest
 * face; focused lean + reduced breath + hidden ticks + steady bright eyes;
 * prompt-open wide mouth + 1.22x held eyes; listening alert eyes + prompt-open
 * mouth + brightened mic bar; speaking relaxed eyes; error amber + glyph.
 * Columns: eyeWiden, eyeRelax, mouthOpen, ticksVisible, breathScale, lean,
 * steadyGaze, micBoost, glow, mouthCurve, warn. `error` reads concerned: the
 * smile arc flattens into a frown (mouthCurve -1) while the amber glyph and
 * amber accents carry the warning.
 */
export const MASCOT_POSES: Readonly<Record<MascotState, MascotPose>> = {
  idle: pose(1, 1, 1, true, 1, 0, false, 1, 1, 1, false),
  focused: pose(1.04, 1, 1, false, 0.4, 0.12, true, 1, 1.2, 1, false),
  'prompt-open': pose(1.22, 1, 2.6, true, 1, 0, true, 1, 1.1, 1, false),
  listening: pose(1.16, 1, 2.6, false, 1, 0, false, 2.2, 1.15, 1, false),
  speaking: pose(1, 0.62, 1, false, 1, 0, false, 1, 1, 1, false),
  error: pose(1.08, 1, 1, false, 1, 0, false, 1, 1, -1, true),
};

/**
 * The accessible announcement for each named state: the human words a screen
 * reader receives through the live region (what `data-mascot-state` gives
 * automation). One stable sentence per state, so the announcement changes
 * only on a state transition — never on a glance or physics tick.
 */
export const MASCOT_STATE_ANNOUNCEMENTS: Readonly<Record<MascotState, string>> = {
  idle: 'PIP is idle at rest',
  focused: 'PIP is focused, working on the task',
  'prompt-open': 'PIP prompt panel is open',
  listening: 'PIP is listening for speech',
  speaking: 'PIP is speaking a response',
  error: 'PIP error: something failed',
};

/** The accessible announcement for a named state. Pure lookup. */
export function announcementForState(state: MascotState): string {
  return MASCOT_STATE_ANNOUNCEMENTS[state];
}

/** The pose for a named state. Pure lookup into the table. */
export function poseForState(state: MascotState): MascotPose {
  return MASCOT_POSES[state];
}
