// Unit tests for the session API client's pure parsing and status mapping.
// The fetch wrappers are thin (like prompt/submit.ts); the honest parsing of
// the frozen {ok, response|error, exitCode} envelope family is tested here —
// never a fabricated list, never a fake success.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  parseDiscardResponse,
  parseSessionsResponse,
  statusLabel,
  type SessionSummary,
} from './client.ts';

const oneSession: SessionSummary = {
  id: 'sess-a',
  status: 'completed',
  prompt: 'fix the build',
  lastCompleted: 2,
};

test('parseSessionsResponse accepts the success envelope and keeps the list', () => {
  const result = parseSessionsResponse(
    { ok: true, sessions: [oneSession], exitCode: 0 },
    200,
  );
  assert.deepEqual(result, { ok: true, sessions: [oneSession], exitCode: 0 });
});

test('parseSessionsResponse keeps the honest empty list (store disabled)', () => {
  const result = parseSessionsResponse({ ok: true, sessions: [], exitCode: 0 }, 200);
  assert.deepEqual(result, { ok: true, sessions: [], exitCode: 0 });
  assert.ok(Array.isArray(result.ok && result.sessions), 'sessions is always a list on success');
});

test('parseSessionsResponse drops malformed entries but keeps the well-formed ones', () => {
  const result = parseSessionsResponse(
    {
      ok: true,
      sessions: [oneSession, { id: 42 }, null, { status: 'running' }, { id: 'sess-b', status: 'running' }],
      exitCode: 0,
    },
    200,
  );
  assert.equal(result.ok, true);
  if (!result.ok) return;
  assert.deepEqual(
    result.sessions.map((s) => s.id),
    ['sess-a', 'sess-b'],
  );
});

test('parseSessionsResponse answers an ok:false envelope honestly', () => {
  const result = parseSessionsResponse({ ok: false, error: 'state store unreadable', exitCode: 2 }, 500);
  assert.deepEqual(result, { ok: false, error: 'state store unreadable', exitCode: 2 });
});

test('parseSessionsResponse never fabricates a list from a malformed body', () => {
  for (const body of [null, 'sessions', 42, { ok: true }, { ok: true, sessions: 'nope' }, { ok: 'yes' }]) {
    const result = parseSessionsResponse(body, 200);
    assert.equal(result.ok, false, `body ${JSON.stringify(body)} must not parse as success`);
    if (result.ok) continue;
    assert.match(result.error, /\/api\/sessions/);
    assert.ok(result.exitCode > 0, 'a malformed body is never exit code 0');
  }
});

test('parseDiscardResponse accepts the success envelope', () => {
  assert.deepEqual(parseDiscardResponse({ ok: true, exitCode: 0 }, 200), { ok: true, exitCode: 0 });
});

test('parseDiscardResponse surfaces the honest failure (409 running, 404 unknown)', () => {
  assert.deepEqual(
    parseDiscardResponse({ ok: false, error: 'discard: session busy: cancel it first', exitCode: 1 }, 409),
    { ok: false, error: 'discard: session busy: cancel it first', exitCode: 1 },
  );
  assert.deepEqual(
    parseDiscardResponse({ ok: false, error: 'unknown session "x"', exitCode: 1 }, 404),
    { ok: false, error: 'unknown session "x"', exitCode: 1 },
  );
});

test('parseDiscardResponse never fakes a success from a malformed body', () => {
  for (const body of [null, 'ok', {}, { ok: 'true' }, { ok: false }]) {
    const result = parseDiscardResponse(body, 200);
    assert.equal(result.ok, false, `body ${JSON.stringify(body)} must not parse as success`);
    if (result.ok) continue;
    assert.match(result.error, /\/api\/sessions\/discard/);
    assert.ok(result.exitCode > 0);
  }
});

test('statusLabel maps the server vocabulary and passes unknown statuses through honestly', () => {
  assert.equal(statusLabel('running'), 'running');
  assert.equal(statusLabel('completed'), 'completed');
  assert.equal(statusLabel('failed'), 'failed');
  assert.equal(statusLabel('cancelled'), 'cancelled');
  // An unknown status is never relabelled into a known one — it renders as-is.
  assert.equal(statusLabel('stopped'), 'stopped');
  assert.equal(statusLabel('weird-state'), 'weird-state');
  assert.equal(statusLabel(''), 'unknown');
});
// Wave 6 (odd/tasks/pip-flow-cards.md S2): the additive optional `steps`
// array on GET /api/sessions entries — real typed states, never fabricated.

test('parseSessionsResponse parses the additive steps array and omits it when absent', () => {
  const result = parseSessionsResponse(
    {
      ok: true,
      sessions: [
        {
          id: 'sess-a',
          status: 'running',
          lastCompleted: 0,
          steps: [
            { index: 1, command: 'go test ./...', state: 'running' },
            { index: 2, command: 'npm run build', state: 'pending' },
          ],
        },
        { id: 'sess-b', status: 'completed', lastCompleted: 1 },
      ],
      exitCode: 0,
    },
    200,
  );
  assert.equal(result.ok, true);
  if (!result.ok) return;
  assert.deepEqual(result.sessions[0].steps, [
    { index: 1, command: 'go test ./...', state: 'running' },
    { index: 2, command: 'npm run build', state: 'pending' },
  ]);
  assert.equal('steps' in result.sessions[1], false, 'an absent steps field is never fabricated');
});

test('parseSessionsResponse drops malformed step entries and unknown states', () => {
  const result = parseSessionsResponse(
    {
      ok: true,
      sessions: [
        {
          id: 'sess-a',
          status: 'running',
          lastCompleted: 0,
          steps: [
            { index: 1, command: 'ls', state: 'verified' },
            { index: 2, command: 'x', state: 'passed' },
            null,
          ],
        },
      ],
      exitCode: 0,
    },
    200,
  );
  assert.equal(result.ok, true);
  if (!result.ok) return;
  assert.deepEqual(result.sessions[0].steps, [{ index: 1, command: 'ls', state: 'verified' }]);
});

test('listSessionsViaBridge normalizes the bridge answer honestly', async () => {
  const { listSessionsViaBridge } = await import('./client.ts');
  const ok = await listSessionsViaBridge(async () => ({
    reached: true,
    status: 200,
    body: {
      ok: true,
      sessions: [
        {
          id: 'sess-1',
          status: 'running',
          lastCompleted: 0,
          steps: [{ index: 1, command: 'ls', state: 'running' }],
        },
      ],
      exitCode: 0,
    },
  }));
  assert.equal(ok.ok, true);
  if (ok.ok) assert.deepEqual(ok.sessions[0].steps, [{ index: 1, command: 'ls', state: 'running' }]);

  const offline = await listSessionsViaBridge(async () => ({
    reached: false,
    url: 'http://127.0.0.1:8798',
    detail: 'connect ECONNREFUSED',
  }));
  assert.equal(offline.ok, false);
  if (!offline.ok) {
    assert.match(offline.error, /pip serve is not running at http:\/\/127\.0\.0\.1:8798/);
    assert.equal(offline.exitCode, 2);
  }
});
