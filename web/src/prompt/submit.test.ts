// Unit tests for the thin same-origin prompt client (E1-b).
// The fetch implementation is injected; the server is never touched. The
// frozen {ok, response|error, exitCode} envelope stays exact — the additive
// "session" field is surfaced only when the server really returned a usable
// one, never fabricated.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  submitPrompt,
  submitPromptViaBridge,
  type PetPromptBridge,
  type PetPromptBridgeResult,
} from './submit.ts';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

/** A stub bridge returning one fixed result — the network is never touched. */
function bridgeReturning(result: PetPromptBridgeResult): PetPromptBridge {
  return { prompt: async () => result };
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
    // The same-origin browser path never marks a failure offline: the
    // offline marker belongs to the Electron bridge path only (S3).
    assert.equal(result.offline, undefined);
  }
});

// S3 — the desktop pet's prompt client: it reaches pip serve through the
// Electron main bridge (preload.cjs → main.cjs → POST /api/prompt). The
// bridge result is injected; the network is never touched in tests.

test('bridge success normalizes the frozen envelope (additive session surfaced)', async () => {
  const result = await submitPromptViaBridge('hola', undefined, bridgeReturning({
    reached: true,
    status: 200,
    body: { ok: true, response: 'hi', session: 'sess-123', exitCode: 0 },
  }));
  assert.equal(result.ok, true);
  if (result.ok) {
    assert.equal(result.response, 'hi');
    assert.equal(result.session, 'sess-123');
    assert.equal(result.exitCode, 0);
  }
});

test('the bridge body carries the held session additively (continue path)', async () => {
  const seen: unknown[] = [];
  const bridge: PetPromptBridge = {
    prompt: async (payload) => {
      seen.push(payload);
      return { reached: true, status: 200, body: { ok: true, response: 'ok', session: 'sess-old', exitCode: 0 } };
    },
  };
  const result = await submitPromptViaBridge('more work', 'sess-old', bridge);
  assert.deepEqual(seen, [{ prompt: 'more work', session: 'sess-old' }]);
  assert.equal(result.ok, true);
});

test('without a held session the bridge body is exactly {prompt}', async () => {
  const seen: unknown[] = [];
  const bridge: PetPromptBridge = {
    prompt: async (payload) => {
      seen.push(payload);
      return { reached: true, status: 200, body: { ok: true, response: 'ok', exitCode: 0 } };
    },
  };
  await submitPromptViaBridge('hola', '', bridge);
  await submitPromptViaBridge('hola', undefined, bridge);
  assert.deepEqual(seen, [{ prompt: 'hola' }, { prompt: 'hola' }]);
});

test('a failure the server really answered is a plain failure, never offline', async () => {
  const result = await submitPromptViaBridge('hola', undefined, bridgeReturning({
    reached: true,
    status: 400,
    body: { ok: false, error: 'prompt request: session busy "x"', exitCode: 1 },
  }));
  assert.equal(result.ok, false);
  if (!result.ok) {
    assert.equal(result.offline, undefined, 'a server-answered failure is not an offline state');
    assert.match(result.error, /session busy/);
    assert.equal(result.exitCode, 1);
  }
});

test('no server listening is an honest offline failure naming the URL', async () => {
  const result = await submitPromptViaBridge('hola', undefined, bridgeReturning({
    reached: false,
    url: 'http://127.0.0.1:8798',
    detail: 'connect ECONNREFUSED 127.0.0.1:8798',
  }));
  assert.equal(result.ok, false);
  if (!result.ok) {
    assert.equal(result.offline, true, 'the pet must not read this as an agent failure');
    assert.equal(result.exitCode, 2);
    assert.match(result.error, /pip serve is not running at http:\/\/127\.0\.0\.1:8798/);
    assert.match(result.error, /not running/);
    assert.match(result.error, /ECONNREFUSED/);
  }
});

test('a non-JSON bridge body is an honest invalid-response failure', async () => {
  const result = await submitPromptViaBridge('hola', undefined, bridgeReturning({
    reached: true,
    status: 502,
    body: null,
  }));
  assert.equal(result.ok, false);
  if (!result.ok) {
    assert.equal(result.offline, undefined);
    assert.match(result.error, /invalid response from \/api\/prompt \(HTTP 502\)/);
    assert.equal(result.exitCode, 2);
  }
});

test('an unexpected bridge body stays honest, never a fake success', async () => {
  const result = await submitPromptViaBridge('hola', undefined, bridgeReturning({
    reached: true,
    status: 200,
    body: { ok: true },
  }));
  assert.equal(result.ok, false);
  if (!result.ok) {
    assert.match(result.error, /unexpected response from \/api\/prompt \(HTTP 200\)/);
  }
});

test('a throwing bridge is reported honestly, never offline', async () => {
  const bridge: PetPromptBridge = {
    prompt: async () => {
      throw new Error('No handler registered for "pet:prompt"');
    },
  };
  const result = await submitPromptViaBridge('hola', undefined, bridge);
  assert.equal(result.ok, false);
  if (!result.ok) {
    assert.equal(result.offline, undefined, 'a broken bridge is not proof the server is down');
    assert.match(result.error, /No handler registered/);
    assert.equal(result.exitCode, 2);
  }
});
// T2/T3 — the additive `messages` field (S1): the turn the prompt added
// (user/assistant/observation, same shape as GET /api/transcript). It is
// surfaced only when the server really returned it; a missing or malformed
// field stays undefined and the existing `response` string keeps its meaning.

test('success surfaces the additive messages field when present', async () => {
  const result = await submitPrompt('hola', 'sess-1', async () =>
    jsonResponse({
      ok: true,
      response: 'hi',
      session: 'sess-1',
      messages: [
        { role: 'user', text: 'hola' },
        { role: 'assistant', text: 'Running `ls`.' },
        { role: 'observation', text: 'command "ls" exited 0' },
        { role: 'assistant', text: 'hi' },
      ],
      exitCode: 0,
    }),
  );
  assert.equal(result.ok, true);
  if (result.ok) {
    assert.equal(result.response, 'hi');
    assert.deepEqual(result.messages, [
      { role: 'user', text: 'hola' },
      { role: 'assistant', text: 'Running `ls`.' },
      { role: 'observation', text: 'command "ls" exited 0' },
      { role: 'assistant', text: 'hi' },
    ]);
  }
});

test('a missing or malformed messages field stays undefined, never fabricated', async () => {
  for (const body of [
    { ok: true, response: 'hi', exitCode: 0 },
    { ok: true, response: 'hi', messages: 'nope', exitCode: 0 },
    { ok: true, response: 'hi', messages: null, exitCode: 0 },
  ]) {
    const result = await submitPrompt('hola', undefined, async () => jsonResponse(body));
    assert.equal(result.ok, true);
    if (result.ok) assert.equal(result.messages, undefined);
  }
});

test('the bridge path surfaces the additive messages field too', async () => {
  const result = await submitPromptViaBridge('hola', undefined, bridgeReturning({
    reached: true,
    status: 200,
    body: {
      ok: true,
      response: 'hi',
      session: 'sess-1',
      messages: [{ role: 'user', text: 'hola' }, { role: 'assistant', text: 'hi' }],
      exitCode: 0,
    },
  }));
  assert.equal(result.ok, true);
  if (result.ok) {
    assert.deepEqual(result.messages, [
      { role: 'user', text: 'hola' },
      { role: 'assistant', text: 'hi' },
    ]);
  }
});

// Wave 6 (odd/tasks/pip-flow-cards.md S1): the additive optional `cards`
// field of POST /api/prompt — surfaced only when the server really returned
// an array, never fabricated.

test('success surfaces the additive cards field when present', async () => {
  const result = await submitPrompt('go test', 'sess-1', async () =>
    jsonResponse({
      ok: true,
      response: 'ok',
      session: 'sess-1',
      cards: [
        {
          command: 'go test ./...',
          phase: 'executed',
          verified: true,
          exitCode: 0,
          output: 'ok  pkg 0.1s',
          reason: '',
        },
      ],
      exitCode: 0,
    }),
  );
  assert.equal(result.ok, true);
  if (result.ok) {
    assert.deepEqual(result.cards, [
      {
        command: 'go test ./...',
        phase: 'executed',
        verified: true,
        exitCode: 0,
        output: 'ok  pkg 0.1s',
        reason: '',
      },
    ]);
  }
});

test('a missing or malformed cards field stays undefined, never fabricated', async () => {
  for (const body of [
    { ok: true, response: 'hi', exitCode: 0 },
    { ok: true, response: 'hi', cards: 'nope', exitCode: 0 },
    { ok: true, response: 'hi', cards: null, exitCode: 0 },
  ]) {
    const result = await submitPrompt('hola', undefined, async () => jsonResponse(body));
    assert.equal(result.ok, true);
    if (result.ok) assert.equal(result.cards, undefined);
  }
});
