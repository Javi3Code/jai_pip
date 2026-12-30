/**
 * The PIP type system (S1): the single source of truth for the surface's
 * font stacks, size scale and role tokens. The same values live as CSS custom
 * properties in ../index.css (`:root`); the unit test pins them together so
 * the surface never drifts back to ad-hoc sizes.
 *
 * Pure module: no DOM, no React, no side effects.
 */

/** The size scale tokens, in px — strictly increasing. */
export const TYPE_SCALE = {
  micro: 9.5,
  label: 10.5,
  body: 12,
  emphasis: 13,
  title: 15,
  display: 19,
} as const;

export type TypeSizeToken = keyof typeof TYPE_SCALE;

/** Family roles: system display cut, system UI sans, true monospace. */
export type TypeFamily = 'sans' | 'display' | 'mono';

export interface TypeRole {
  /** Scale token name (a key of TYPE_SCALE). */
  size: TypeSizeToken;
  /** Font stack role. */
  family: TypeFamily;
  /** Font weight. */
  weight: number;
  /** Line height multiplier. */
  leading: number;
  /** Letter spacing token value. */
  tracking: string;
}

export type TypeRoleName = 'display' | 'body' | 'label' | 'mono' | 'meta' | 'code';

/** Named roles: every piece of surface text uses one of these. */
export const TYPE_ROLES: Record<TypeRoleName, TypeRole> = {
  display: { size: 'title', family: 'display', weight: 700, leading: 1.18, tracking: '-0.015em' },
  body: { size: 'body', family: 'sans', weight: 450, leading: 1.5, tracking: '0.005em' },
  label: { size: 'label', family: 'sans', weight: 650, leading: 1.2, tracking: '0.12em' },
  mono: { size: 'body', family: 'mono', weight: 500, leading: 1.55, tracking: '0' },
  meta: { size: 'micro', family: 'mono', weight: 500, leading: 1.35, tracking: '0.08em' },
  code: { size: 'label', family: 'mono', weight: 450, leading: 1.55, tracking: '0' },
};

export const TYPOGRAPHY = {
  /** System UI sans for body, labels and controls. */
  fontSans:
    '-apple-system, "SF Pro Text", ui-sans-serif, "Helvetica Neue", "Segoe UI", Roboto, sans-serif',
  /** True monospace for code blocks, ledger metadata and instrument readouts. */
  fontMono: 'ui-monospace, "SF Mono", "JetBrains Mono", Menlo, monospace',
  /** Display stack for headings and titles (system display cut). */
  fontDisplay:
    '-apple-system, "SF Pro Display", "SF Pro Text", ui-sans-serif, "Helvetica Neue", "Segoe UI", Roboto, sans-serif',
  scale: TYPE_SCALE,
  roles: TYPE_ROLES,
} as const;

/**
 * The CSS custom properties `index.css` :root must declare, derived from the
 * module so the test can compare them verbatim (no duplicated literals).
 */
export function cssTokenValues(): Record<string, string> {
  const { scale, roles, fontSans, fontMono, fontDisplay } = TYPOGRAPHY;
  return {
    '--pip-font-sans': fontSans,
    '--pip-font-mono': fontMono,
    '--pip-font-display': fontDisplay,
    '--pip-font-2xs': `${scale.micro}px`,
    '--pip-font-xs': `${scale.label}px`,
    '--pip-font-sm': `${scale.body}px`,
    '--pip-font-md': `${scale.emphasis}px`,
    '--pip-font-lg': `${scale.title}px`,
    '--pip-font-xl': `${scale.display}px`,
    '--pip-leading-display': String(roles.display.leading),
    '--pip-leading-tight': '1.35',
    '--pip-leading-body': String(roles.body.leading),
    '--pip-leading-mono': String(roles.mono.leading),
    '--pip-tracking-display': roles.display.tracking,
    '--pip-tracking-body': roles.body.tracking,
    '--pip-tracking-label': roles.label.tracking,
    '--pip-tracking-meta': roles.meta.tracking,
  };
}
