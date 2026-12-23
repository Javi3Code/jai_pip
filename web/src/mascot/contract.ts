/**
 * PIP visual-contract constants — the single source of truth for the rest-pose
 * scene, derived from `design/pip-mascot.md` ("Visual contract" section).
 *
 * Pure module: NO three.js imports, no DOM, no side effects. The 3D scene and
 * any future tests read their part inventory, palette and proportions from
 * here so the contract stays testable in isolation.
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
