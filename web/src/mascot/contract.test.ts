// Unit test for the pure visual-contract module.
// Asserts the contract constants only — no three.js, no DOM.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  EYE_COUNT,
  PALETTE,
  PART_IDS,
  PROPORTIONS,
  type PartId,
} from './contract.ts';

const HEX = /^#[0-9a-fA-F]{6}$/;

test('contract declares exactly two eyes', () => {
  assert.equal(EYE_COUNT, 2);
  const eyeParts = PART_IDS.filter((id) => id.startsWith('eye'));
  assert.equal(eyeParts.length, EYE_COUNT, 'eye part count must match EYE_COUNT');
});

test('palette covers every contract colour with a valid hex', () => {
  const required = [
    'bodyWhite',
    'visorDark',
    'cyanGlow',
    'warningAmber',
    'smilePink',
    'charcoal',
    'feetDark',
    'backgroundNavy',
    'keyLightCool',
    'floorBounceWarm',
  ] as const;
  for (const name of required) {
    const value: string | undefined = PALETTE[name];
    assert.equal(typeof value, 'string', `palette entry missing: ${name}`);
    assert.match(value as string, HEX, `palette entry not a hex colour: ${name}`);
  }
});

test('part inventory lists every rest-pose part exactly once', () => {
  const required: PartId[] = [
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
  ];
  for (const part of required) {
    assert.ok(PART_IDS.includes(part), `missing part: ${part}`);
  }
  assert.equal(
    new Set(PART_IDS).size,
    PART_IDS.length,
    'duplicate part ids in inventory',
  );
});

test('proportions match the contract numbers', () => {
  assert.equal(PROPORTIONS.eyeAspect, 2.2, 'eye pill aspect must be ~1:2.2');
  assert.equal(
    PROPORTIONS.visorCornerRadiusRatio,
    0.4,
    'visor corner radius is ~40% of its height',
  );
  assert.ok(PROPORTIONS.bodyRadius > 0, 'body radius must be positive');
});
