// Unit tests for the GET /api/transcript client (T3, S1).
// The fetch implementation and the Electron pet bridge are injected; the
// network is never touched in tests.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  fetchTranscript,
  fetchTranscriptViaBridge,
  type PetTranscriptBridge,
} from './client.ts';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

test('fetchTranscript reads the transcript for the encoded session id', async () => {
  const result = await fetchTranscript('sess/1', async (input, init) => {
    assert.equal(input, '/api/transcript?session=sess%2F1');
    assert.equal(init?.method ?? 'GET', 'GET');
    return jsonResponse({
      ok: true,
      session: 'sess/1',
      messages: [{ role: 'user', text: 'hola' }],
    });
  });
  assert.deepEqual(result, {
    ok: true,
    session: 'sess/1',
    messages: [{ role: 'user', text: 'hola' }],
    exitCode: 0,
  });
});

test('fetchTranscript surfaces a 400 body honestly', async () => {
  const result = await fetchTranscript('..', async () =>
    jsonResponse({ ok: false, error: 'transcript: invalid session id ".."', exitCode: 1 }, 400),
  );
  assert.deepEqual(result, {
    ok: false,
    error: 'transcript: invalid session id ".."',
    exitCode: 1,
  });
});

test('fetchTranscript reports a transport failure honestly', async () => {
  const result = await fetchTranscript('sess-1', async () => {
    throw new Error('connection refused');
  });
  assert.equal(result.ok, false);
  if (result.ok) return;
  assert.match(result.error, /transport failure: could not reach \/api\/transcript/);
  assert.match(result.error, /connection refused/);
  assert.equal(result.exitCode, 2);
});

test('fetchTranscript reports a non-JSON body honestly', async () => {
  const result = await fetchTranscript('sess-1', async () => new Response('not json', { status: 500 }));
  assert.equal(result.ok, false);
  if (result.ok) return;
  assert.match(result.error, /invalid response from \/api\/transcript \(HTTP 500\)/);
  assert.equal(result.exitCode, 2);
});

test('fetchTranscriptViaBridge normalizes the bridge answer', async () => {
  const seen: unknown[] = [];
  const bridge: PetTranscriptBridge = async (payload) => {
    seen.push(payload);
    return {
      reached: true,
      status: 200,
      body: { ok: true, session: 'sess-1', messages: [{ role: 'assistant', text: 'hi' }] },
    };
  };
  const result = await fetchTranscriptViaBridge('sess-1', bridge);
  assert.deepEqual(seen, [{ session: 'sess-1' }]);
  assert.deepEqual(result, {
    ok: true,
    session: 'sess-1',
    messages: [{ role: 'assistant', text: 'hi' }],
    exitCode: 0,
  });
});

test('fetchTranscriptViaBridge reports an offline bridge honestly', async () => {
  const result = await fetchTranscriptViaBridge('sess-1', async () => ({
    reached: false,
    url: 'http://127.0.0.1:8798',
    detail: 'connect ECONNREFUSED',
  }));
  assert.equal(result.ok, false);
  if (result.ok) return;
  assert.match(result.error, /pip serve is not running at http:\/\/127\.0\.0\.1:8798/);
  assert.match(result.error, /ECONNREFUSED/);
  assert.equal(result.exitCode, 2);
});

test('fetchTranscriptViaBridge reports a non-JSON bridge body honestly', async () => {
  const result = await fetchTranscriptViaBridge('sess-1', async () => ({
    reached: true,
    status: 502,
    body: null,
  }));
  assert.equal(result.ok, false);
  if (result.ok) return;
  assert.match(result.error, /invalid response from \/api\/transcript \(HTTP 502\)/);
  assert.equal(result.exitCode, 2);
});

test('fetchTranscriptViaBridge reports a throwing bridge honestly', async () => {
  const result = await fetchTranscriptViaBridge('sess-1', async () => {
    throw new Error('No handler registered for "pet:transcript"');
  });
  assert.equal(result.ok, false);
  if (result.ok) return;
  assert.match(result.error, /transcript bridge failure/);
  assert.match(result.error, /No handler registered/);
  assert.equal(result.exitCode, 2);
});
