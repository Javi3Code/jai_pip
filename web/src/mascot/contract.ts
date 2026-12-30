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
  /**
   * Warning accent for the `error` state (design/pip-mascot.md, state
   * table): the cyan accents — eye glow, visor rim, mic bar, HUD dot — shift
   * to this amber, and the visor shows a warning glyph in it.
   */
  warningAmber: '#ffb020',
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
 * Tunable parameters of the idle gaze / attention behaviour (design/pip-mascot.md
 * "3D and physics"): subtle eye drift and micro-saccades at rest, and pointer
 * following across the visor with damped inertia. Offsets are small angular
 * displacements on the eye shell, bounded so the pills stay inside the visor.
 * While the prompt panel is open the eyes stay in place ("Visual contract"),
 * and reduced motion holds them at rest. The pure module `./gaze.ts` consumes
 * these constants.
 */
export const GAZE = {
  /** Horizontal gaze limit on the eye shell, in radians (look left/right). */
  maxOffsetX: 0.16,
  /** Vertical gaze limit on the eye shell, in radians (look up/down). */
  maxOffsetY: 0.1,
  /** Spring stiffness pulling the gaze toward its target (inertia). */
  springStiffness: 40,
  /** Damping of the gaze velocity — the ease-out of the settle. */
  damping: 8,
  /** Velocity cap so a jump in the target cannot snap the eyes. */
  maxVelocity: 1.6,
  /** Shortest gap between two idle micro-saccades, in seconds. */
  saccadeMinIntervalSeconds: 1.4,
  /** Longest gap between two idle micro-saccades, in seconds. */
  saccadeMaxIntervalSeconds: 3.8,
  /** Idle micro-saccade amplitude (fraction of the gaze limit). */
  saccadeAmplitude: 0.45,
  /** Slow idle eye drift amplitude (fraction of the gaze limit). */
  driftAmplitude: 0.12,
  /** Slow idle eye drift rate, in radians per second. */
  driftRate: 0.9,
  /** Vertical drift phase offset, so the drift is not a plain diagonal. */
  driftVerticalPhase: 1.3,
} as const;

/**
 * Evolution tunables (C3, S8: the form changes at level thresholds). The
 * stage table in ./evolution.ts is built index-aligned from these arrays:
 * stage 0 is the base contract form, stage `i` (i >= 1) starts at
 * `thresholds[i - 1]`. Every number the form uses lives here — the pure
 * selection module stays deterministic and the balance is tunable.
 */
export const EVOLUTION = {
  /** Levels at which the form changes (ascending). */
  thresholds: [5, 10, 20, 35] as readonly number[],
  /** Body scale multiplier per stage (index-aligned, restrained to fit the frame). */
  scales: [1, 1.04, 1.08, 1.12, 1.16] as readonly number[],
  /** Accent glow multiplier per stage (index-aligned). */
  glow: [1, 1.15, 1.3, 1.5, 1.7] as readonly number[],
  /** Accessory rendered per stage (index-aligned). */
  accessories: ['none', 'none', 'halo', 'halo', 'crown'] as readonly string[],
  /** Orbiting sparks rendered per stage (index-aligned). */
  orbiters: [false, false, false, true, true] as readonly boolean[],
  /** Stable stage ids, index-aligned. */
  names: ['spark', 'glow', 'pulse', 'surge', 'zenith'] as readonly string[],
} as const;

/**
 * Evolution accessory layout tunables (design/pip-mascot.md, "Evolution and
 * skin layout"): the halo, crown and orbiting sparks sit INSIDE the camera
 * frame for every stage. The pure frame-fit check in ./layout.ts proves the
 * bounds against the camera; the scene reads these constants so nothing is
 * baked twice. Sizes are in root-local scene units (the evolution scale and
 * the floor-preserving lift apply on top).
 */
export const EVOLUTION_LAYOUT = {
  /** Root lift per evolution scale unit — keeps the feet on the floor. */
  liftPerScale: 1.3,
  /** Orbiting sparks (surge/zenith): count, orbit radius, vertical bob, spark radius. */
  orbiterCount: 3,
  orbiterRadius: 1.15,
  orbiterBob: 0.1,
  orbiterSize: 0.045,
  /** Halo ring (pulse/surge): height above the body centre, ring + tube radius. */
  haloY: 1.2,
  haloRadius: 0.34,
  haloTube: 0.024,
  /** Crown (zenith): band height/radius/tube, and the point cone size and offset. */
  crownY: 1.13,
  crownRadius: 0.28,
  crownTube: 0.03,
  crownConeRadius: 0.06,
  crownConeHeight: 0.12,
  crownConeY: 0.05,
} as const;

/**
 * Tunable parameters of the juice feedback bursts (C4: glow, particles and
 * ring feedback for level-up / XP gain / care). The pure state machine in
 * ./juice.ts consumes these — durations and intensities are tunable, never
 * baked into the scene. Reduced motion keeps a short glow pulse and drops
 * the ring and the particles.
 */
export const JUICE = {
  /** Duration of a normal burst (XP gain / care), in seconds. */
  burstSeconds: 0.9,
  /** Duration of a level-up burst, in seconds. */
  levelUpSeconds: 1.6,
  /** Reduced motion: duration of the steady glow pulse, in seconds. */
  reducedSeconds: 0.5,
  /** Peak additive glow boost on the accent materials. */
  glowBoost: 2.2,
  /** Number of particles in a normal burst. */
  particleCount: 14,
  /** Particle flight distance at full spread, in scene units. */
  particleDistance: 1.6,
  /** Expanding ring scale at full expansion (level-up only). */
  ringScale: 2.4,
  /** Ring opacity at the burst start (fades to 0). */
  ringOpacity: 0.8,
} as const;

/**
 * Tunable parameters of the mood-driven expression (C2 presentation): how
 * fast the face scalars (eye width/height, mouth curve, mouth openness,
 * glow) ease toward the current mood's target. The per-mood targets live in
 * ./expression.ts as pure data.
 */
export const EXPRESSION = {
  /** Easing rate toward the mood target, per second (exponential ease). */
  easeRate: 6,
} as const;

/**
 * How a skin is unlocked (D3, S1). A skin is a palette/accent variant
 * ORTHOGONAL to the evolution form — the composition is evolution form x
 * skin palette. Unlock state persists in the meta save (../progression/
 * meta.ts); the pure resolution lives in ./skins.ts.
 */
export type SkinUnlock =
  /** Always available (the contract palette). */
  | { kind: 'default' }
  /** Unlocked when the named achievement (../progression/achievements.ts) is. */
  | { kind: 'achievement'; achievementId: string }
  /** Unlocked at a best-streak threshold (days). */
  | { kind: 'streak'; days: number }
  /** Unlocked at a cumulative completed-quests threshold. */
  | { kind: 'quests'; count: number };

/**
 * Skin tunables (D3, S1): the unlockable palette/accent variants, built
 * index-aligned from these arrays by the pure table in ./skins.ts — the
 * same pattern as EVOLUTION/JUICE. Every colour a skin uses lives here; the
 * composition stays evolution form x skin palette (a skin never replaces
 * the form). The `classic` entry IS the contract palette (PALETTE above).
 */
export const SKINS = {
  /** Stable skin ids, index-aligned. */
  ids: ['classic', 'mint', 'sunset', 'midnight', 'aurora'] as readonly string[],
  /** Display names, index-aligned. */
  names: ['Classic', 'Mint', 'Sunset', 'Midnight', 'Aurora'] as readonly string[],
  /** Body colour per skin, index-aligned. */
  body: ['#f5f8fc', '#eafaf1', '#fff3e8', '#1b2233', '#f2ecff'] as readonly string[],
  /** Visor colour per skin, index-aligned. */
  visor: ['#0b0e14', '#0b1410', '#1a0f0a', '#05070d', '#120b1c'] as readonly string[],
  /** Accent glow colour per skin, index-aligned. */
  accent: ['#3fd9ff', '#4dffb0', '#ff9a3f', '#7f8cff', '#c07fff'] as readonly string[],
  /** Mouth colour per skin, index-aligned. */
  mouth: ['#ffb9cd', '#b9ffd9', '#ffc4b9', '#b9c4ff', '#e3b9ff'] as readonly string[],
  /** Unlock rule per skin, index-aligned. */
  unlocks: [
    { kind: 'default' },
    { kind: 'achievement', achievementId: 'first-steps' },
    { kind: 'achievement', achievementId: 'century' },
    { kind: 'streak', days: 3 },
    { kind: 'quests', count: 5 },
  ] as readonly SkinUnlock[],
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

/**
 * Tunable parameters of the "zampa" effect (spec S2): when PIP eats a prompt
 * the pet WINDOW itself shrinks in small visible steps toward the mouth, the
 * mouth opens exaggeratedly wide, the front end is drawn into the mouth and
 * swallowed, then the window returns to its normal size. The pure state
 * machine in ./zampa.ts consumes these — step count, durations, final size
 * and mouth target are tunable, never baked into the scene or the shell.
 */
export const ZAMPA = {
  /** Number of visible shrink steps (the contract asks for at least 8). */
  steps: 10,
  /** Total shrink time in seconds (contract: roughly 0.5-0.8s). */
  shrinkSeconds: 0.7,
  /** Duration of the swallow (the front end drawn into the mouth), seconds. */
  swallowSeconds: 0.32,
  /** Duration of the restore back to the normal size, seconds. */
  restoreSeconds: 0.34,
  /** Number of visible steps on the way back up to full size. */
  restoreSteps: 6,
  /**
   * Final window/stage scale of the shrink: small enough that the ball
   * visibly dominates the frame, large enough that the mascot's clear box
   * (form + margin) ALWAYS fits inside the window — the ball is never
   * clipped by a window edge (S2 review follow-up; proven by the framing
   * containment test and the capture probe). At 520x480 this is 250x230.
   */
  minScale: 0.48,
  /** Exaggerated mouth scale target (wider than the plain eat mouth). */
  mouthOpenWide: 3.6,
  /** Reduced motion: how long the honest indicator stays, in seconds. */
  reducedNoticeSeconds: 0.9,
} as const;

/**
 * Mascot surface grooming constants (S1): the lighting, material response and
 * eye-bloom tunables the scene reads so the polished look stays tunable from
 * one place (never baked into Mascot.tsx). The bloom is limited to the eyes —
 * no other part carries a halo.
 */
export const MATERIALS = {
  /** Body shell: glossy white with a tight clearcoat. */
  bodyRoughness: 0.24,
  bodyClearcoat: 1,
  bodyClearcoatRoughness: 0.12,
  bodyEnvIntensity: 0.55,
  /** Dark visor: glossy depth without blowing out to grey. */
  visorRoughness: 0.1,
  visorClearcoat: 1,
  visorClearcoatRoughness: 0.06,
  visorEnvIntensity: 0.2,
  /** Charcoal hardware (headband, ear cups, boom mic). */
  hardwareRoughness: 0.42,
  hardwareMetalness: 0.32,
  /** Feet: matte dark rubber. */
  feetRoughness: 0.62,
  feetMetalness: 0.08,
  /** Eye bloom: soft additive halo limited to the two cyan eyes. */
  eyeBloomRadius: 0.46,
  eyeBloomOpacity: 0.5,
  /** Environment light strength on the scene (soft studio fill). */
  environmentIntensity: 0.3,
} as const;
