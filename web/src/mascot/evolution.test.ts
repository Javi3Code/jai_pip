// Unit tests for the pure evolution form-selection (C3, S8): the stage is a
// deterministic function of the level, with honest boundaries at the
// thresholds and a clamped base stage below level 1.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  EVOLUTION_STAGES,
  evolutionRatioToNext,
  evolutionStageForLevel,
  nextEvolutionStage,
} from './evolution.ts';
import { EVOLUTION } from './contract.ts';

test('the stage table is index-aligned with the contract tunables', () => {
  assert.equal(EVOLUTION_STAGES.length, EVOLUTION.thresholds.length + 1);
  assert.equal(EVOLUTION_STAGES.length, EVOLUTION.scales.length);
  assert.equal(EVOLUTION_STAGES.length, EVOLUTION.glow.length);
  assert.equal(EVOLUTION_STAGES.length, EVOLUTION.accessories.length);
  assert.equal(EVOLUTION_STAGES.length, EVOLUTION.orbiters.length);
  assert.equal(EVOLUTION_STAGES.length, EVOLUTION.names.length);
  EVOLUTION_STAGES.forEach((stage, i) => {
    assert.equal(stage.minLevel, i === 0 ? 1 : EVOLUTION.thresholds[i - 1]);
    assert.equal(stage.scale, EVOLUTION.scales[i]);
    assert.equal(stage.glow, EVOLUTION.glow[i]);
    assert.equal(stage.accessory, EVOLUTION.accessories[i]);
    assert.equal(stage.orbiters, EVOLUTION.orbiters[i]);
    assert.equal(stage.name, EVOLUTION.names[i]);
  });
});

test('the form grows monotonically: scales and glow never shrink', () => {
  for (let i = 1; i < EVOLUTION_STAGES.length; i++) {
    assert.ok(EVOLUTION_STAGES[i].scale >= EVOLUTION_STAGES[i - 1].scale);
    assert.ok(EVOLUTION_STAGES[i].glow >= EVOLUTION_STAGES[i - 1].glow);
  }
  assert.equal(EVOLUTION_STAGES[0].scale, 1, 'the base stage is the contract body');
});

test('the stage is the last threshold reached by the level (boundaries inclusive)', () => {
  const thresholds = EVOLUTION.thresholds;
  assert.equal(evolutionStageForLevel(1).id, 'spark');
  assert.equal(evolutionStageForLevel(thresholds[0] - 1).id, 'spark');
  assert.equal(evolutionStageForLevel(thresholds[0]).id, 'glow', 'threshold is inclusive');
  assert.equal(evolutionStageForLevel(thresholds[1] - 1).id, 'glow');
  assert.equal(evolutionStageForLevel(thresholds[1]).id, 'pulse');
  assert.equal(evolutionStageForLevel(thresholds[2] - 1).id, 'pulse');
  assert.equal(evolutionStageForLevel(thresholds[2]).id, 'surge');
  assert.equal(evolutionStageForLevel(thresholds[3] - 1).id, 'surge');
  assert.equal(evolutionStageForLevel(thresholds[3]).id, 'zenith');
  assert.equal(evolutionStageForLevel(9999).id, 'zenith', 'past the last threshold stays at the top');
});

test('levels below 1 clamp to the base stage honestly', () => {
  assert.equal(evolutionStageForLevel(0).id, 'spark');
  assert.equal(evolutionStageForLevel(-5).id, 'spark');
});

test('the stage ids are unique and stable', () => {
  const ids = EVOLUTION_STAGES.map((stage) => stage.id);
  assert.equal(new Set(ids).size, ids.length, 'duplicate stage ids');
});

test('nextEvolutionStage is null at the top stage and the following stage otherwise', () => {
  assert.equal(nextEvolutionStage(1)?.id, 'glow');
  assert.equal(nextEvolutionStage(EVOLUTION.thresholds[0])?.id, 'pulse');
  assert.equal(nextEvolutionStage(EVOLUTION.thresholds.at(-1)!), null, 'top stage has no next');
  assert.equal(nextEvolutionStage(9999), null);
});

test('evolutionRatioToNext measures progress toward the next stage, 1 at the top', () => {
  const first = EVOLUTION.thresholds[0];
  const second = EVOLUTION.thresholds[1];
  assert.equal(evolutionRatioToNext(1), 0, 'at the stage start the ratio is 0');
  assert.equal(evolutionRatioToNext(first), 0, 'a threshold start is a stage start');
  const mid = Math.floor((first + second) / 2);
  const ratio = evolutionRatioToNext(mid);
  assert.ok(ratio > 0 && ratio < 1, `mid-level ratio must be interior, got ${ratio}`);
  assert.equal(evolutionRatioToNext(second), 0);
  assert.equal(evolutionRatioToNext(EVOLUTION.thresholds.at(-1)!), 1, 'top stage is complete');
  assert.equal(evolutionRatioToNext(9999), 1);
});