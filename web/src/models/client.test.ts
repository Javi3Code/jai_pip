// Unit tests for the model catalogue / selection clients (T4, S2).
// Pins the contract: GET /api/models success with the chat-capable list and
// active id, POST /api/model success, 400/502 honest error bodies and the
// fail-closed unexpected-body handling.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  listModels,
  listModelsViaBridge,
  parseModelsResponse,
  parseSelectModelResponse,
  selectModel,
  selectModelViaBridge,
  type PetModelsBridge,
  type PetSelectModelBridge,
} from './client.ts';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

test('parseModelsResponse keeps the catalogue fields and the active id', () => {
  const result = parseModelsResponse(
    {
      ok: true,
      active: 'qwen4',
      models: [
        { id: 'qwen4', type: 'vlm', maxModelLen: 262144, ownedBy: 'omlx' },
        { id: 'qwen2', type: 'llm' },
      ],
    },
    200,
  );
  assert.deepEqual(result, {
    ok: true,
    active: 'qwen4',
    models: [
      { id: 'qwen4', type: 'vlm', maxModelLen: 262144, ownedBy: 'omlx' },
      { id: 'qwen2', type: 'llm' },
    ],
    exitCode: 0,
  });
});

test('parseModelsResponse keeps an empty active id (server default decides)', () => {
  const result = parseModelsResponse(
    { ok: true, active: '', models: [{ id: 'm1', type: 'llm' }] },
    200,
  );
  assert.equal(result.ok, true);
  if (result.ok) assert.equal(result.active, '');
});

test('parseModelsResponse drops malformed model entries, never inventing one', () => {
  const result = parseModelsResponse(
    { ok: true, active: 'ok-model', models: [{ id: 'ok-model', type: 'llm' }, { id: '' }, null, 'x'] },
    200,
  );
  assert.equal(result.ok, true);
  if (result.ok) assert.deepEqual(result.models, [{ id: 'ok-model', type: 'llm' }]);
});

test('parseModelsResponse surfaces the 502 catalogue failure body honestly', () => {
  const result = parseModelsResponse(
    { ok: false, error: 'models catalogue unreadable: omlx-client models exited 2', exitCode: 2 },
    502,
  );
  assert.deepEqual(result, {
    ok: false,
    error: 'models catalogue unreadable: omlx-client models exited 2',
    exitCode: 2,
  });
});

test('parseModelsResponse reports an unexpected body honestly', () => {
  const result = parseModelsResponse({ ok: true }, 200);
  assert.equal(result.ok, false);
  if (result.ok) return;
  assert.match(result.error, /unexpected response from \/api\/models \(HTTP 200\)/);
  assert.equal(result.exitCode, 2);
});

test('parseSelectModelResponse surfaces the 200 active id', () => {
  assert.deepEqual(parseSelectModelResponse({ ok: true, active: 'qwen4' }, 200), {
    ok: true,
    active: 'qwen4',
    exitCode: 0,
  });
});

test('parseSelectModelResponse surfaces 400 unknown/not-chat-capable honestly', () => {
  const result = parseSelectModelResponse(
    { ok: false, error: 'model "embed" is not chat-capable', exitCode: 1 },
    400,
  );
  assert.deepEqual(result, {
    ok: false,
    error: 'model "embed" is not chat-capable',
    exitCode: 1,
  });
});

test('parseSelectModelResponse surfaces the 502 catalogue failure honestly', () => {
  const result = parseSelectModelResponse(
    { ok: false, error: 'catalogue unreadable', exitCode: 2 },
    502,
  );
  assert.deepEqual(result, { ok: false, error: 'catalogue unreadable', exitCode: 2 });
});

test('parseSelectModelResponse reports an unexpected body honestly', () => {
  const result = parseSelectModelResponse({ ok: true }, 200);
  assert.equal(result.ok, false);
  if (result.ok) return;
  assert.match(result.error, /unexpected response from \/api\/model \(HTTP 200\)/);
  assert.equal(result.exitCode, 2);
});

test('listModels reads GET /api/models', async () => {
  const result = await listModels(async (input, init) => {
    assert.equal(input, '/api/models');
    assert.equal(init?.method ?? 'GET', 'GET');
    return jsonResponse({ ok: true, active: 'qwen4', models: [{ id: 'qwen4', type: 'vlm' }] });
  });
  assert.equal(result.ok, true);
  if (result.ok) {
    assert.equal(result.active, 'qwen4');
    assert.deepEqual(result.models, [{ id: 'qwen4', type: 'vlm' }]);
  }
});

test('listModels reports a transport failure honestly', async () => {
  const result = await listModels(async () => {
    throw new Error('connection refused');
  });
  assert.equal(result.ok, false);
  if (result.ok) return;
  assert.match(result.error, /transport failure: could not reach \/api\/models/);
  assert.equal(result.exitCode, 2);
});

test('selectModel POSTs /api/model with the chosen id', async () => {
  const result = await selectModel('qwen4', async (input, init) => {
    assert.equal(input, '/api/model');
    assert.equal(init?.method, 'POST');
    assert.deepEqual(JSON.parse(String(init?.body)), { model: 'qwen4' });
    return jsonResponse({ ok: true, active: 'qwen4' });
  });
  assert.deepEqual(result, { ok: true, active: 'qwen4', exitCode: 0 });
});

test('selectModel reports an invalid JSON body honestly', async () => {
  const result = await selectModel('qwen4', async () => new Response('nope', { status: 502 }));
  assert.equal(result.ok, false);
  if (result.ok) return;
  assert.match(result.error, /invalid response from \/api\/model \(HTTP 502\)/);
  assert.equal(result.exitCode, 2);
});

test('listModelsViaBridge normalizes the bridge answer', async () => {
  const bridge: PetModelsBridge = async () => ({
    reached: true,
    status: 200,
    body: { ok: true, active: 'qwen4', models: [{ id: 'qwen4', type: 'vlm' }] },
  });
  const result = await listModelsViaBridge(bridge);
  assert.equal(result.ok, true);
  if (result.ok) assert.equal(result.active, 'qwen4');
});

test('listModelsViaBridge reports an offline bridge honestly', async () => {
  const result = await listModelsViaBridge(async () => ({
    reached: false,
    url: 'http://127.0.0.1:8798',
    detail: 'connect ECONNREFUSED',
  }));
  assert.equal(result.ok, false);
  if (result.ok) return;
  assert.match(result.error, /pip serve is not running at http:\/\/127\.0\.0\.1:8798/);
  assert.equal(result.exitCode, 2);
});

test('listModelsViaBridge reports a throwing bridge honestly', async () => {
  const result = await listModelsViaBridge(async () => {
    throw new Error('No handler registered for "pet:models"');
  });
  assert.equal(result.ok, false);
  if (result.ok) return;
  assert.match(result.error, /models bridge failure/);
  assert.equal(result.exitCode, 2);
});

test('selectModelViaBridge forwards the model id and normalizes the answer', async () => {
  const seen: unknown[] = [];
  const bridge: PetSelectModelBridge = async (payload) => {
    seen.push(payload);
    return { reached: true, status: 200, body: { ok: true, active: 'qwen4' } };
  };
  const result = await selectModelViaBridge('qwen4', bridge);
  assert.deepEqual(seen, [{ model: 'qwen4' }]);
  assert.deepEqual(result, { ok: true, active: 'qwen4', exitCode: 0 });
});

test('selectModelViaBridge surfaces a 400 body honestly', async () => {
  const result = await selectModelViaBridge('bogus', async () => ({
    reached: true,
    status: 400,
    body: { ok: false, error: 'model "bogus" is unknown', exitCode: 1 },
  }));
  assert.deepEqual(result, { ok: false, error: 'model "bogus" is unknown', exitCode: 1 });
});
