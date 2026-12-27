/**
 * The pure generic-pill descriptor for the rack's generic render path.
 *
 * Any gadget registered through the public SDK whose id has NO specialized
 * render branch in the scene (App.tsx) renders through this descriptor: a
 * generic pill with the mount's label, an icon glyph (with a generic
 * fallback for unknown icon strings), an optional active indicator, and the
 * press. This is the pure half of that render path — unit-testable, no DOM,
 * no React — so a third-party gadget renders and presses with NO core edit.
 */
import type { GadgetMount } from './registry.ts';

/**
 * The glyph rendered for an icon string the SDK does not know (including a
 * missing icon). A generic sparkle — never a crash, never an empty pill.
 */
export const GENERIC_ICON_FALLBACK = '✦';

/**
 * The glyphs the scene knows for the icon names its own gadgets use. The
 * map stays open: an unknown icon string resolves to GENERIC_ICON_FALLBACK,
 * so third-party icons never break the generic path.
 */
const GENERIC_ICON_GLYPHS: Record<string, string> = {
  speaker: '🔊',
  wave: '〰',
  copy: '⧉',
  plus: '＋',
  sessions: '☰',
  palette: '🎨',
};

/**
 * Resolve the glyph for an icon name: the known glyph when the SDK knows the
 * name, the generic fallback otherwise (unknown string or missing icon).
 * Pure.
 */
export function resolveGenericIconGlyph(icon: string | undefined): string {
  if (icon === undefined) return GENERIC_ICON_FALLBACK;
  return GENERIC_ICON_GLYPHS[icon] ?? GENERIC_ICON_FALLBACK;
}

/** The pure description of a generic pill rendered for a gadget mount. */
export interface GenericPillDescriptor {
  /** The mount's label, verbatim. */
  label: string;
  /** The icon glyph: a known glyph, or the generic fallback. */
  glyph: string;
  /** Whether the mount reports itself active (the active indicator lights). */
  active: boolean;
  /** The accessible label of the pill. */
  ariaLabel: string;
}

/**
 * Describe the generic pill for a gadget mount. Pure: label and active state
 * come from the mount, the glyph from the icon (with the generic fallback),
 * and the accessible label says so when the gadget is active.
 */
export function genericPillDescriptor(mount: GadgetMount): GenericPillDescriptor {
  const active = mount.active === true;
  return {
    label: mount.label,
    glyph: resolveGenericIconGlyph(mount.icon),
    active,
    ariaLabel: active ? `${mount.label} (active)` : mount.label,
  };
}