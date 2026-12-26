// Unit tests for the client-side session id guard and minter.
// The client mirror of the server's path-traversal guard (internal/session
// validSessionID): a session id must be non-empty, a single path component
// and not "." or ".." — the server validates too, the client never sends a
// known-invalid id.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { isValidSessionId, mintSessionId } from './id.ts';

test('isValidSessionId accepts plain single-component ids', () => {
  assert.equal(isValidSessionId('sess-1'), true);
  assert.equal(isValidSessionId('abc123'), true);
  assert.equal(isValidSessionId('a'), true);
  assert.equal(isValidSessionId('2026-12-26T10:00:00Z'), true);
});

test('isValidSessionId rejects empty, dot and traversal ids', () => {
  assert.equal(isValidSessionId(''), false);
  assert.equal(isValidSessionId('.'), false);
  assert.equal(isValidSessionId('..'), false);
});

test('isValidSessionId rejects ids containing path separators', () => {
  assert.equal(isValidSessionId('a/b'), false);
  assert.equal(isValidSessionId('a\\b'), false);
  assert.equal(isValidSessionId('/absolute'), false);
  assert.equal(isValidSessionId('trailing/'), false);
  assert.equal(isValidSessionId('./relative'), false);
  assert.equal(isValidSessionId('parent/..'), false);
});

test('mintSessionId returns a valid id by default', () => {
  const id = mintSessionId();
  assert.equal(typeof id, 'string');
  assert.ok(id.length > 0, 'a minted id is never empty');
  assert.equal(isValidSessionId(id), true, 'a minted id always passes the guard');
});

test('mintSessionId mints distinct ids across calls', () => {
  const ids = new Set<string>();
  for (let i = 0; i < 50; i++) ids.add(mintSessionId());
  assert.equal(ids.size, 50, 'every minted id is distinct');
});

test('mintSessionId accepts an injected generator and validates its output', () => {
  assert.equal(mintSessionId(() => 'injected-id'), 'injected-id');
  // An injected generator producing an invalid id is still rejected by the
  // guard used at the adoption boundary (resolveNewSession), never adopted.
  assert.equal(isValidSessionId(mintSessionId(() => 'bad/id')), false);
});