// Unit tests for the pure model-selector panel state (T4, S2).
// Pure transitions only — no DOM, no fetch. The panel lists the catalogue,
// marks the active model, allows a selection and surfaces catalogue and
// selection failures honestly instead of an empty list.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  initialModelsState,
  modelsReducer,
  type ModelsAction,
  type ModelsState,
} from './state.ts';

const MODELS = [
  { id: 'qwen4', type: 'vlm' },
  { id: 'qwen2', type: 'llm' },
];

function apply(state: ModelsState, ...actions: ModelsAction[]): ModelsState {
  return actions.reduce(modelsReducer, state);
}

test('initial state is closed with nothing listed', () => {
  assert.deepEqual(initialModelsState, {
    open: false,
    loading: false,
    loaded: false,
    models: [],
    active: '',
    error: null,
    actionError: null,
    busyId: null,
  });
});

test('opening starts a fresh list load and clears stale state', () => {
  const state = apply(
    { ...initialModelsState, active: 'qwen4', error: 'old', actionError: 'old action' },
    { type: 'open' },
  );
  assert.equal(state.open, true);
  assert.equal(state.loading, true);
  assert.equal(state.error, null);
  assert.equal(state.actionError, null);
  assert.deepEqual(state.models, []);
  assert.equal(state.active, 'qwen4', 'the pill keeps the last honest active id while reloading');
  assert.deepEqual(apply(state, { type: 'open' }), state);
});

test('listLoaded stores the catalogue, the active id and the loaded flag', () => {
  const state = apply(initialModelsState, { type: 'listLoaded', models: MODELS, active: 'qwen4' });
  assert.equal(state.loading, false);
  assert.equal(state.loaded, true);
  assert.deepEqual(state.models, MODELS);
  assert.equal(state.active, 'qwen4');
  assert.equal(state.error, null);
});

test('listLoaded works while the panel is closed (pill boot refresh)', () => {
  const state = apply(initialModelsState, { type: 'listLoaded', models: MODELS, active: 'qwen2' });
  assert.equal(state.open, false);
  assert.equal(state.active, 'qwen2');
});

test('listFailed records the catalogue error and clears the list honestly', () => {
  const state = apply(
    { ...initialModelsState, open: true, loading: true, models: MODELS, active: 'qwen4' },
    { type: 'listFailed', error: 'catalogue unreadable: omlx-client models exited 2' },
  );
  assert.equal(state.loading, false);
  assert.equal(state.loaded, false);
  assert.deepEqual(state.models, []);
  assert.equal(state.error, 'catalogue unreadable: omlx-client models exited 2');
});

test('selectStarted only applies to a listed model', () => {
  const loaded = apply(initialModelsState, { type: 'listLoaded', models: MODELS, active: 'qwen4' });
  assert.deepEqual(
    apply(loaded, { type: 'selectStarted', id: 'not-listed' }),
    loaded,
    'an unlisted id never becomes busy',
  );
  const busy = apply(loaded, { type: 'selectStarted', id: 'qwen2' });
  assert.equal(busy.busyId, 'qwen2');
});

test('selectSucceeded for the busy model updates the active mark', () => {
  const state = apply(
    initialModelsState,
    { type: 'listLoaded', models: MODELS, active: '' },
    { type: 'selectStarted', id: 'qwen4' },
    { type: 'selectSucceeded', id: 'qwen4', active: 'qwen4' },
  );
  assert.equal(state.active, 'qwen4');
  assert.equal(state.busyId, null);
  assert.equal(state.actionError, null);
  assert.deepEqual(state.models, MODELS);
});

test('a stale selection result for another model is ignored', () => {
  const state = apply(
    initialModelsState,
    { type: 'listLoaded', models: MODELS, active: 'qwen4' },
    { type: 'selectStarted', id: 'qwen4' },
  );
  assert.deepEqual(
    apply(state, { type: 'selectSucceeded', id: 'qwen2', active: 'qwen2' }),
    state,
  );
  assert.deepEqual(apply(state, { type: 'selectFailed', id: 'qwen2', error: 'x' }), state);
});

test('selectFailed records the honest error and keeps the list and active id', () => {
  const state = apply(
    initialModelsState,
    { type: 'listLoaded', models: MODELS, active: 'qwen4' },
    { type: 'selectStarted', id: 'qwen2' },
    { type: 'selectFailed', id: 'qwen2', error: 'model "qwen2" is not chat-capable' },
  );
  assert.equal(state.busyId, null);
  assert.equal(state.actionError, 'model "qwen2" is not chat-capable');
  assert.equal(state.active, 'qwen4');
  assert.deepEqual(state.models, MODELS);
});

test('closing resets the panel but keeps the active id for the pill', () => {
  const state = apply(
    initialModelsState,
    { type: 'open' },
    { type: 'listLoaded', models: MODELS, active: 'qwen4' },
    { type: 'close' },
  );
  assert.deepEqual(state, { ...initialModelsState, active: 'qwen4' });
  assert.deepEqual(apply(initialModelsState, { type: 'close' }), initialModelsState);
});
