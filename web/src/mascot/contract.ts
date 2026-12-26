/**
 * PIP visual-contract constants — the single source of truth for the rest-pose
 * scene and the tunable physics behaviour, derived from `design/pip-mascot.md`
 * ("Visual contract" and "3D and physics" sections).
 *
 * Pure module: NO three.js imports, no DOM, no side effects. The 3D scene and
 * any future tests read their part inventory, palette, proportions and physics
 * parameters from here so the contract stays testable in isolation.
 */

/** The contract mandates exactly two glowing cyan pill eyes. */
export const EYE_COUNT = 2;

/**
 * Palette hex values. Body/visor/glow reads follow the contract palette note:
 * white body, charcoal hardware, cyan glow accents, deep navy background,
 * soft pink mouth. Cool key light from the upper left, warm floor bounce.
 */
export const PALETTE = {
  /** Glossy white sphere body. */
  bodyWhite: '#f5f8fc',
  /** Large black glossy visor faceplate. */
  visorDark: '#0b0e14',
  /** Cyan glow accents: visor rim, eyes, headband strip, ear ring, mic bar, ticks. */
  cyanGlow: '#3fd9ff',
  /** Small pink/lilac smile, softly glowing. */
  smilePink: '#ffb9cd',
  /** Charcoal hardware: headband and ear cups. */
  charcoal: '#23262c',
  /** Dark grey hemispherical feet. */
  feetDark: '#3a3f47',
  /** Deep navy background stage. */
  backgroundNavy: '#0a0f1a',
  /** Cool key light from the upper left. */
  keyLightCool: '#bcd6ff',
  /** Warm bounce from the floor. */
  floorBounceWarm: '#ffd9a8',
} as const;

export type PaletteName = keyof typeof PALETTE;

/**
 * Part inventory of the rest pose. Every mesh the scene renders for the
 * contract must appear here exactly once.
 */
export const PART_IDS = [
  'body',
  'visor',
  'eyeLeft',
  'eyeRight',
  'mouth',
  'headband',
  'headbandStrip',
  'earCupLeft',
  'earCupRight',
  'earRingRight',
  'boomMic',
  'boomMicCapsule',
  'footLeft',
  'footRight',
  'idleTickLeft',
  'idleTickRight',
] as const;

export type PartId = (typeof PART_IDS)[number];

/**
 * Proportions fixed by the contract text:
 * - eyes are vertical pills of roughly 1:2.2 aspect,
 * - the visor is a wide rounded rectangle with corner radius ~40% of height,
 * - the body is the unit sphere the other parts are placed against.
 */
export const PROPORTIONS = {
  /** Unit radius of the glossy white sphere body. */
  bodyRadius: 1,
  /** Eye pill height:width ratio (contract: roughly 1:2.2). */
  eyeAspect: 2.2,
  /** Visor corner radius as a fraction of visor height (contract: ~40%). */
  visorCornerRadiusRatio: 0.4,
} as const;

/**
 * Tunable physics parameters (contract "3D and physics"). Every
 * number the simulation uses lives here — breathing amplitude, blink cadence
 * bounds, damping, restitution — so behaviour is never baked into the scene.
 * The pure simulation module `./physics.ts` consumes these constants.
 */
export const PHYSICS = {
  // --- Breathing (slow idle amplitude loop while at rest) ---
  /** Scale amplitude of the breath loop around 1. */
  breathAmplitude: 0.02,
  /** Vertical translation amplitude of the breath loop. */
  breathLiftAmplitude: 0.03,
  /** One full breath cycle, in seconds. */
  breathPeriodSeconds: 4,
  /** Above this speed the breath fades out (breathing is an idle behaviour). */
  restSpeedThreshold: 0.5,

  // --- Blink (periodic blink on a randomized cadence) ---
  /** Shortest gap between two blinks, in seconds. */
  blinkMinIntervalSeconds: 1.6,
  /** Longest gap between two blinks, in seconds. */
  blinkMaxIntervalSeconds: 5.2,
  /** How long one blink lasts, in seconds. */
  blinkDurationSeconds: 0.16,

  // --- Sway / roll (pointer drag with mass, carries motion) ---
  /** Velocity imparted per unit of pointer drag delta. */
  dragImpulse: 0.9,
  /** Screen pixels mapped to one scene unit of drag delta. */
  dragPixelScale: 0.006,
  /** Spring pulling the ball back to its rest position (sway). */
  swayStiffness: 26,
  /** Linear damping — inertia decay (damped settle). */
  swayDamping: 4.5,
  /** How strongly horizontal travel drives roll angle. */
  rollGain: 1.4,
  /** How fast roll velocity approaches its driven target, per second. */
  rollResponse: 6,

  // --- Damped settle / bounce (damping brings it to rest) ---
  /** Downward acceleration, scene units per second squared. */
  gravity: 9.8,
  /** Energy kept on floor contact (0 = dead stop, 1 = perfect bounce). */
  restitution: 0.45,
  /** Impacts slower than this simply rest instead of bouncing. */
  bounceMinSpeed: 0.5,
  /** Ball centre height at rest — the feet hold the body here. */
  restY: 0,
  /** Hard cap on speed so a huge drag cannot fling the ball away. */
  maxSpeed: 12,
} as const;

/**
 * Tunable parameters of the eat-the-prompt animation (spec S3: «el comerse el
 * prompt cuando vamos a enviar realista»). The pure state machine in ./eat.ts
 * consumes these constants — durations, chew count and mouth targets are
 * tunable, never baked into the scene.
 */
export const EAT = {
  /** Anticipation phase: the mouth eases wide open, in seconds. */
  anticipateSeconds: 0.22,
  /** Number of chews in the chomp phase. */
  chewCount: 3,
  /** Duration of one chew (one open-close cycle), in seconds. */
  chewSeconds: 0.16,
  /** Swallow phase: the gulp that closes the mouth, in seconds. */
  swallowSeconds: 0.34,
  /** Mouth scale target at full anticipation / top of a chew. */
  mouthOpenWide: 3.1,
  /** Mouth scale target at the bottom of a chew. */
  mouthOpenChew: 2.2,
  /** Vertical squash amplitude of the swallow gulp (fraction of scale). */
  swallowSquash: 0.14,
  /** Reduced motion: shortened anticipation phase, in seconds. */
  reducedAnticipateSeconds: 0.12,
  /** Reduced motion: shortened swallow phase, in seconds. */
  reducedSwallowSeconds: 0.3,
} as const;
