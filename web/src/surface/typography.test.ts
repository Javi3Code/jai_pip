// Unit tests for the pure type-system contract (S1): the CSS custom
// properties in index.css must express the same scale, stacks and roles the
// surface declares in ./typography.ts — a real hierarchy (display > body >
// label, mono for code/ledger) with consistent line-heights and tracking.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

import { TYPOGRAPHY, cssTokenValues } from './typography.ts';

const CSS_PATH = new URL('../index.css', import.meta.url);

function cssRoot(): string {
  const css = readFileSync(CSS_PATH, 'utf8');
  const match = css.match(/:root\s*\{([\s\S]*?)\n\}/);
  assert.ok(match, ':root block not found in index.css');
  return match[1];
}

function tokenValue(root: string, name: string): string {
  const match = root.match(new RegExp(`${name}\\s*:\\s*([^;]+);`));
  assert.ok(match, `CSS custom property ${name} is not declared in :root`);
  return match[1].trim();
}

function stackFamilies(value: string): string[] {
  return value
    .split(',')
    .map((part) => part.trim().replace(/^['"]|['"]$/g, ''))
    .filter(Boolean);
}

test('font stacks: system UI sans for UI text, a true monospace for code/ledger', () => {
  const sans = stackFamilies(TYPOGRAPHY.fontSans);
  assert.equal(sans[0], '-apple-system');
  assert.ok(sans.includes('SF Pro Text'), 'system UI sans must feature SF Pro Text');
  assert.ok(sans.includes('ui-sans-serif'), 'system UI sans must feature ui-sans-serif');
  assert.ok(sans.includes('Helvetica Neue'));
  assert.equal(sans[sans.length - 1], 'sans-serif');

  const mono = stackFamilies(TYPOGRAPHY.fontMono);
  assert.equal(mono[0], 'ui-monospace');
  assert.ok(mono.includes('SF Mono'));
  assert.ok(mono.includes('JetBrains Mono'));
  assert.ok(mono.includes('Menlo'));
  assert.equal(mono[mono.length - 1], 'monospace');

  const display = stackFamilies(TYPOGRAPHY.fontDisplay);
  assert.equal(display[0], '-apple-system');
  assert.ok(display.includes('SF Pro Display'), 'display role must name SF Pro Display');
  assert.notDeepEqual(display, sans, 'display and body roles are distinct stacks');
});

test('type scale is strictly increasing and covers every role', () => {
  const order = ['micro', 'label', 'body', 'emphasis', 'title', 'display'] as const;
  for (let i = 1; i < order.length; i++) {
    const prev = TYPOGRAPHY.scale[order[i - 1]];
    const next = TYPOGRAPHY.scale[order[i]];
    assert.ok(next > prev, `scale must increase: ${order[i - 1]} ${prev} -> ${order[i]} ${next}`);
  }
  assert.ok(TYPOGRAPHY.scale.body >= 11.5 && TYPOGRAPHY.scale.body <= 13, 'body reads at ~12px in the pet window');
  assert.ok(TYPOGRAPHY.scale.label <= 11, 'labels are small and secondary');
  assert.ok(TYPOGRAPHY.scale.display >= 16, 'display is a real heading size');

  for (const [role, spec] of Object.entries(TYPOGRAPHY.roles)) {
    assert.ok(spec.size in TYPOGRAPHY.scale, `${role} must use a scale token`);
    assert.ok(spec.leading > 0 && spec.leading < 2, `${role} leading out of range`);
    assert.ok(typeof spec.tracking === 'string' && spec.tracking.length > 0, `${role} tracking`);
    assert.ok(spec.weight >= 400 && spec.weight <= 800, `${role} weight`);
    assert.ok(spec.family === 'sans' || spec.family === 'display' || spec.family === 'mono');
  }
  const { display, body, label, mono, meta, code } = TYPOGRAPHY.roles;
  assert.ok(TYPOGRAPHY.scale[display.size] > TYPOGRAPHY.scale[body.size], 'display outranks body');
  assert.ok(TYPOGRAPHY.scale[body.size] > TYPOGRAPHY.scale[label.size], 'body outranks label');
  assert.equal(body.family, 'sans');
  assert.equal(label.family, 'sans');
  assert.equal(mono.family, 'mono');
  assert.equal(code.family, 'mono');
  assert.ok(meta.family === 'mono' || meta.family === 'sans');
  assert.equal(label.tracking, '0.12em', 'labels carry consistent wide tracking');
  assert.ok(body.leading >= 1.4, 'body leading gives comfortable reading');
  assert.ok(mono.leading >= 1.4, 'mono leading matches the ledger rhythm');
  assert.ok(code.leading >= 1.4);
});

test('index.css declares the same stacks, scale and role tokens as the module', () => {
  const root = cssRoot();
  assert.deepEqual(
    stackFamilies(tokenValue(root, '--pip-font-sans')),
    stackFamilies(TYPOGRAPHY.fontSans),
    '--pip-font-sans drifted from typography.ts',
  );
  assert.deepEqual(
    stackFamilies(tokenValue(root, '--pip-font-mono')),
    stackFamilies(TYPOGRAPHY.fontMono),
    '--pip-font-mono drifted from typography.ts',
  );
  assert.deepEqual(
    stackFamilies(tokenValue(root, '--pip-font-display')),
    stackFamilies(TYPOGRAPHY.fontDisplay),
    '--pip-font-display drifted from typography.ts',
  );

  const css = readFileSync(CSS_PATH, 'utf8');
  for (const [token, expected] of Object.entries(cssTokenValues())) {
    assert.equal(
      tokenValue(root, token).replace(/\s+/g, ' '),
      expected.replace(/\s+/g, ' '),
      `CSS token ${token} drifted from typography.ts`,
    );
  }
  // The ad-hoc px overrides are gone: the pet ledger reads the token roles.
  assert.ok(!/font-size:\s*10\.5px/.test(css), 'ad-hoc 10.5px font-size remains in index.css');
  assert.ok(!/font-size:\s*9\.5px/.test(css), 'ad-hoc 9.5px font-size remains in index.css');
  assert.ok(!/font-size:\s*8px/.test(css), 'ad-hoc 8px font-size remains in index.css');
});
