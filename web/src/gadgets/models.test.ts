// Unit tests for the model-selector rack gadget (T4, S2).
// The pure parts are tested here; the DOM wiring in App.tsx is thin and
// untested by design (same split as the sessions/skins gadgets).
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  MODELS_GADGET_ID,
  createModelsGadget,
  modelPillLabel,
} from './models.ts';

test('modelPillLabel names the active model or the server default', () => {
  assert.equal(modelPillLabel('qwen4'), 'qwen4');
  assert.equal(modelPillLabel(''), 'default');
  assert.equal(modelPillLabel('   '), 'default');
});

test('the models gadget press opens the panel', async () => {
  const opened: number[] = [];
  const failures: string[] = [];
  const gadget = createModelsGadget({
    openPanel: () => opened.push(1),
    reportFailure: (error) => failures.push(error),
  });
  assert.equal(gadget.id, MODELS_GADGET_ID);
  assert.equal(gadget.label, 'Model');
  await gadget.onPress();
  assert.equal(opened.length, 1);
  assert.deepEqual(failures, []);
});

test('the models gadget press reports a throwing opener honestly', async () => {
  const failures: string[] = [];
  const gadget = createModelsGadget({
    openPanel: () => {
      throw new Error('panel exploded');
    },
    reportFailure: (error) => failures.push(error),
  });
  await gadget.onPress();
  assert.equal(failures.length, 1);
  assert.match(failures[0], /models gadget/);
  assert.match(failures[0], /panel exploded/);
});
