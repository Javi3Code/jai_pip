/**
 * Pure skins/unlockables layer (D3, S1): the palette/accent variants PIP
 * can wear.
 *
 * Pure module: NO three.js imports, no DOM, no side effects — the same
 * pattern as ./evolution.ts. The skin table is built index-aligned from the
 * `SKINS` tunables in ./contract.ts; the R3F component (./Mascot.tsx) reads
 * the selected skin's palette and feeds it to the accent material and the
 * body/visor/mouth colours.
 *
 * A skin is ORTHOGONAL to evolution: a palette/accent variant, never a
 * replacement — the composition is evolution form x skin palette. Unlock
 * state persists in the meta save (../progression/meta.ts); this module
 * only resolves which skins are unlocked and decides selections honestly.
 *
 * Honesty invariant: an unknown or locked skin is refused with a named
 * error — never a silent swap, never a fabricated unlock.
 */

import { SKINS, type SkinUnlock } from './contract.ts';

export { SKINS };

/** The colours a skin overrides (the contract palette is the fallback). */
export interface SkinPalette {
  /** Body colour. */
  body: string;
  /** Visor colour. */
  visor: string;
  /** Accent glow colour (eyes, rim, strip, rings, mic bar, particles). */
  accent: string;
  /** Mouth colour. */
  mouth: string;
}

/** One skin: identity, palette and how it is unlocked. */
export interface Skin {
  /** Stable skin id (SKINS.ids; persisted in the meta save). */
  id: string;
  /** Display name (SKINS.names). */
  name: string;
  /** The palette this skin paints. */
  palette: SkinPalette;
  /** How the skin is unlocked (SKINS.unlocks). */
  unlock: SkinUnlock;
}

/** The full skin table, index-aligned with the SKINS tunables. */
export const SKIN_TABLE: readonly Skin[] = SKINS.ids.map((id, i) => ({
  id,
  name: SKINS.names[i],
  palette: {
    body: SKINS.body[i],
    visor: SKINS.visor[i],
    accent: SKINS.accent[i],
    mouth: SKINS.mouth[i],
  },
  unlock: SKINS.unlocks[i],
}));

/** Find a skin by id, or null when unknown. Pure. */
export function skinById(id: string): Skin | null {
  return SKIN_TABLE.find((skin) => skin.id === id) ?? null;
}

/** The context the unlock resolution reads (plain data — no meta import). */
export interface SkinUnlockContext {
  /** The unlocked achievement ids (../progression/achievements.ts). */
  unlockedAchievements: readonly string[];
  /** The best daily streak ever. */
  bestStreak: number;
  /** Cumulative completed daily quests. */
  questsCompleted: number;
}

/**
 * Every skin whose unlock condition is met, in table order. Pure: the
 * conditions are monotone (achievements only accumulate, bestStreak and
 * questsCompleted never decrease), so the resolved set never shrinks.
 */
export function resolveUnlockedSkins(context: SkinUnlockContext): readonly string[] {
  const unlocked: string[] = [];
  for (const skin of SKIN_TABLE) {
    const rule = skin.unlock;
    const met =
      rule.kind === 'default' ||
      (rule.kind === 'achievement' && context.unlockedAchievements.includes(rule.achievementId)) ||
      (rule.kind === 'streak' && context.bestStreak >= rule.days) ||
      (rule.kind === 'quests' && context.questsCompleted >= rule.count);
    if (met) unlocked.push(skin.id);
  }
  return unlocked;
}

/** The honest outcome of a skin selection: never a fake switch. */
export type SkinSelectionResult = { ok: true; skin: string } | { ok: false; error: string };

/**
 * Select a skin. Pure: an unknown skin or a locked skin is refused with a
 * named error — the current selection is never silently swapped.
 */
export function setSkin(
  _current: string | null,
  id: string,
  unlocked: readonly string[],
): SkinSelectionResult {
  if (skinById(id) === null) {
    return { ok: false, error: `skins: unknown skin "${id}"` };
  }
  if (!unlocked.includes(id)) {
    return { ok: false, error: `skins: "${id}" is locked — earn achievements, keep a streak and complete quests to unlock it` };
  }
  return { ok: true, skin: id };
}