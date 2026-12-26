// Unit tests for the thin same-origin prompt client (E1-b).
// The fetch implementation is injected; the server is never touched. The
// frozen {ok, response|error, exitCode} envelope stays exact — the additive
// "session" field is surfaced only when the server really returned a usable
// one, never fabricated.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { submitPrompt } from './submit.ts';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

test('success surfaces the additive session field (server-minted id)', async () => {
  const result = await submitPrompt('hola', undefined, async () =>
    jsonResponse({ ok: true, response: 'hi', session: 'sess-123', exitCode: 0 }),
  );
  assert.equal(result.ok, true);
  if (result.ok) {
    assert.equal(result.response, 'hi');
    assert.equal(result.session, 'sess-123');
    assert.equal(result.exitCode, 0);
  }
});

test('success without a session field stays honest — session is undefined', async () => {
  const result = await submitPrompt('hola', undefined, async () =>
    jsonResponse({ ok: true, response: 'hi', exitCode: 0 }),
  );
  assert.equal(result.ok, true);
  if (result.ok) {
    assert.equal(result.session, undefined, 'a missing session field is never fabricated');
  }
});

test('a non-string or empty session field is never surfaced', async () => {
  for (const bad of ['', 42, null, {}, true]) {
    const result = await submitPrompt('hola', undefined, async () =>
      jsonResponse({ ok: true, response: 'hi', session: bad, exitCode: 0 }),
    );
    assert.equal(result.ok, true);
    if (result.ok) {
      assert.equal(result.session, undefined, `session ${JSON.stringify(bad)} must not surface`);
    }
  }
});

test('the request body carries the held session additively (continue path)', async () => {
  const result = await submitPrompt('more work', 'sess-old', async (input, init) => {
    assert.equal(input, '/api/prompt');
    assert.equal(init?.method, 'POST');
    assert.deepEqual(JSON.parse(String(init?.body)), { prompt: 'more work', session: 'sess-old' });
    return jsonResponse({ ok: true, response: 'ok', session: 'sess-old', exitCode: 0 });
  });
  assert.equal(result.ok, true);
  if (result.ok) {
    assert.equal(result.session, 'sess-old', 'the echoed id keeps the session current');
  }
});

test('without a held session the body is exactly {prompt}', async () => {
  await submitPrompt('hola', undefined, async (_input, init) => {
    assert.deepEqual(JSON.parse(String(init?.body)), { prompt: 'hola' });
    return jsonResponse({ ok: true, response: 'ok', exitCode: 0 });
  });
});

test('an empty session argument is not sent', async () => {
  await submitPrompt('hola', '', async (_input, init) => {
    assert.deepEqual(JSON.parse(String(init?.body)), { prompt: 'hola' });
    return jsonResponse({ ok: true, response: 'ok', exitCode: 0 });
  });
});

test('failure envelope is unchanged (no session key)', async () => {
  const result = await submitPrompt('hola', undefined, async () =>
    jsonResponse({ ok: false, error: 'prompt request: session busy "x"', exitCode: 1 }, 400),
  );
  assert.equal(result.ok, false);
  if (!result.ok) {
    assert.match(result.error, /session busy/);
    assert.equal(result.exitCode, 1);
  }
});

test('malformed body is an honest failure, never a fake success', async () => {
  const result = await submitPrompt('hola', undefined, async () => jsonResponse({ ok: true }, 200));
  assert.equal(result.ok, false);
  if (!result.ok) {
    assert.match(result.error, /unexpected response/);
  }
});

test('transport failure is reported honestly', async () => {
  const result = await submitPrompt('hola', undefined, async () => {
    throw new Error('connection refused');
  });
  assert.equal(result.ok, false);
  if (!result.ok) {
    assert.match(result.error, /connection refused/);
    assert.equal(result.exitCode, 2);
  }
});