// Unit tests for the pure mood-expression mapping (C2 presentation):
// every mood maps to a face target, and the eased step converges to it.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  MOOD_EXPRESSIONS,
  MOUTH_CAVITY_SCALE,
  createExpressionState,
  expressionForMood,
  mouthColorFor,
  mouthLayers,
  stepExpression,
} from './expression.ts';
import { PALETTE } from './contract.ts';
import type { Mood } from '../progression/mood.ts';

const MOODS: readonly Mood[] = ['happy', 'neutral', 'sad', 'excited', 'tired', 'love'];

test('every mood has an expression target', () => {
  for (const mood of MOODS) {
    const expression = expressionForMood(mood);
    assert.ok(expression, `missing expression for mood: ${mood}`);
    assert.ok(expression.eyeWidth > 0, `${mood}: eyeWidth must be positive`);
    assert.ok(expression.eyeHeight > 0, `${mood}: eyeHeight must be positive`);
    assert.ok(expression.curve >= -1 && expression.curve <= 1, `${mood}: curve must be in [-1, 1]`);
    assert.ok(expression.mouthOpen > 0, `${mood}: mouthOpen must be positive`);
    assert.ok(expression.glow > 0, `${mood}: glow must be positive`);
  }
});

test('the expression table covers exactly the core Mood union', () => {
  assert.deepEqual(Object.keys(MOOD_EXPRESSIONS).sort(), [...MOODS].sort());
});

test('neutral is the resting face: full eyes, smile, contract glow', () => {
  const neutral = expressionForMood('neutral');
  assert.equal(neutral.eyeWidth, 1);
  assert.equal(neutral.eyeHeight, 1);
  assert.equal(neutral.curve, 1);
  assert.equal(neutral.mouthOpen, 1);
  assert.equal(neutral.glow, 1);
});

test('excited reads as the widest, brightest face; sad as the narrowest, dimmest', () => {
  const excited = expressionForMood('excited');
  const sad = expressionForMood('sad');
  assert.ok(excited.eyeWidth > expressionForMood('neutral').eyeWidth, 'excited widens the eyes');
  assert.ok(sad.eyeWidth < expressionForMood('neutral').eyeWidth, 'sad narrows the eyes');
  assert.ok(excited.glow > neutralGlow(), 'excited brightens the accents');
  assert.ok(sad.glow < neutralGlow(), 'sad dims the accents');
});

function neutralGlow(): number {
  return expressionForMood('neutral').glow;
}

test('sad frowns (curve -1) and tired droops (half-closed eyes, softened curve)', () => {
  assert.equal(expressionForMood('sad').curve, -1, 'sad must be a frown');
  const tired = expressionForMood('tired');
  assert.ok(tired.eyeHeight < 0.7, 'tired eyes are half-closed');
  assert.ok(tired.curve < 1 && tired.curve > -1, 'tired mouth is neither a full smile nor a frown');
});

test('love and happy keep the smile and open the mouth a little', () => {
  assert.equal(expressionForMood('love').curve, 1);
  assert.equal(expressionForMood('happy').curve, 1);
  assert.ok(expressionForMood('love').mouthOpen > 1);
  assert.ok(expressionForMood('happy').mouthOpen > 1);
});

test('the fresh expression state is the neutral face', () => {
  assert.deepEqual(createExpressionState(), MOOD_EXPRESSIONS.neutral);
});

test('stepExpression eases every scalar toward the target and converges', () => {
  const start = createExpressionState();
  const target = expressionForMood('excited');
  let current = start;
  // A long enough run of steps must land on (or extremely close to) the target.
  for (let i = 0; i < 600; i++) {
    current = stepExpression(current, target, 1 / 60);
  }
  assert.ok(Math.abs(current.eyeWidth - target.eyeWidth) < 1e-3);
  assert.ok(Math.abs(current.eyeHeight - target.eyeHeight) < 1e-3);
  assert.ok(Math.abs(current.curve - target.curve) < 1e-3);
  assert.ok(Math.abs(current.mouthOpen - target.mouthOpen) < 1e-3);
  assert.ok(Math.abs(current.glow - target.glow) < 1e-3);
});

test('stepExpression moves monotonically between start and target', () => {
  const start = createExpressionState(); // neutral: curve 1
  const target = expressionForMood('sad'); // curve -1
  let current = start;
  let previous = current.curve;
  for (let i = 0; i < 120; i++) {
    current = stepExpression(current, target, 1 / 60);
    assert.ok(current.curve <= previous + 1e-12, 'the curve eases down monotonically');
    previous = current.curve;
  }
  assert.ok(current.curve < 1, 'the curve actually moved toward the frown');
});

test('stepExpression with non-positive dt leaves the state untouched', () => {
  const current = expressionForMood('excited');
  assert.equal(stepExpression(current, expressionForMood('sad'), 0), current);
  assert.equal(stepExpression(current, expressionForMood('sad'), -1), current);
});

test('the mouth tint turns warning amber in error and keeps the smile otherwise', () => {
  assert.equal(mouthColorFor(true, null), PALETTE.warningAmber);
  assert.equal(mouthColorFor(true, '#b9ffd9'), PALETTE.warningAmber, 'error overrides the skin mouth');
  assert.equal(mouthColorFor(false, null), PALETTE.smilePink);
  assert.equal(mouthColorFor(false, '#b9ffd9'), '#b9ffd9', 'idle/focused/speaking keep skin smiles');
});

test('smile and cavity layers are mutually exclusive (no pink band under an open mouth)', () => {
  for (const scale of [0.8, 1, 1.2, MOUTH_CAVITY_SCALE]) {
    const layers = mouthLayers(scale);
    assert.equal(layers.smile, true, `${scale} keeps the smile`);
    assert.equal(layers.cavity, false, `${scale} has no cavity`);
  }
  for (const scale of [MOUTH_CAVITY_SCALE + 0.01, 1.6, 2.2, 2.6, 3.1]) {
    const layers = mouthLayers(scale);
    assert.equal(layers.cavity, true, `${scale} opens the cavity`);
    assert.equal(layers.smile, false, `${scale} hides the smile`);
  }
  for (const bad of [Number.NaN, Number.POSITIVE_INFINITY, -2]) {
    assert.deepEqual(mouthLayers(bad), { cavity: false, smile: true }, String(bad));
  }
});