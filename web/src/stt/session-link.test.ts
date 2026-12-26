// Unit tests for the session-aware STT (headphones) linkage (S4/B6).
// The headphones are the STT gadget and are linked to getting/creating
// sessions: the captured transcript is delivered into the CURRENT session's
// draft, and when no session is held the voice input starts a fresh one.
// Pure state — no DOM, no fetch, no mic. The honesty invariant is load-bearing:
// a mint that fails or produces an invalid id is an honest failure, never a
// fake session and never a fabricated transcript.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { resolveVoiceSession, voiceSessionLink } from './session-link.ts';

// ---------------------------------------------------------------------------
// resolveVoiceSession — which session an STT transcript lands in
// ---------------------------------------------------------------------------

test('resolveVoiceSession reuses the held session (never mints over it)', () => {
  let mints = 0;
  const outcome = resolveVoiceSession('sess-held', () => {
    mints += 1;
    return 'sess-fresh';
  });
  assert.deepEqual(outcome, { ok: true, sessionId: 'sess-held', created: false });
  assert.equal(mints, 0, 'a held session is reused — the minter is never called');
});

test('resolveVoiceSession mints a fresh session when none is held (voice starts one)', () => {
  const outcome = resolveVoiceSession(null, () => 'sess-fresh');
  assert.deepEqual(outcome, { ok: true, sessionId: 'sess-fresh', created: true });
});

test('resolveVoiceSession rejects an invalid minted id honestly', () => {
  for (const bad of ['', '.', '..', 'a/b', 'a\\b']) {
    const outcome = resolveVoiceSession(null, () => bad);
    assert.equal(outcome.ok, false, `invalid id ${JSON.stringify(bad)} must never be adopted`);
    if (outcome.ok) continue;
    assert.match(outcome.error, /voice session/, 'the failing component is named');
  }
});

test('resolveVoiceSession reports a throwing minter honestly and keeps the detail', () => {
  const outcome = resolveVoiceSession(null, () => {
    throw new Error('crypto unavailable');
  });
  assert.equal(outcome.ok, false);
  if (outcome.ok) return;
  assert.match(outcome.error, /voice session/);
  assert.match(outcome.error, /crypto unavailable/, 'the underlying detail is kept');
});

test('resolveVoiceSession never fabricates a session from a held id it cannot trust', () => {
  // A held id is adopted as-is (the store already validated it on adoption);
  // the resolution must not silently swap it for a fresh one.
  const outcome = resolveVoiceSession('sess-current', () => 'sess-other');
  assert.equal(outcome.ok, true);
  if (!outcome.ok) return;
  assert.equal(outcome.sessionId, 'sess-current');
  assert.equal(outcome.created, false);
});

// ---------------------------------------------------------------------------
// voiceSessionLink — the session-linked headphones state + accessible label
// ---------------------------------------------------------------------------

test('voiceSessionLink reports no session held with an honest label', () => {
  const link = voiceSessionLink(null);
  assert.equal(link.sessionHeld, false);
  assert.match(link.label, /no session/i, 'the label says no session is held');
  assert.match(link.label, /starts/i, 'the label says speaking starts a session');
});

test('voiceSessionLink reports a held session with an honest label', () => {
  const link = voiceSessionLink('sess-a');
  assert.equal(link.sessionHeld, true);
  assert.match(link.label, /session/i, 'the label reflects the session linkage');
  assert.doesNotMatch(link.label, /no session/i, 'a held session is never labelled as none');
});

test('voiceSessionLink distinguishes the held and no-session states', () => {
  const held = voiceSessionLink('sess-a');
  const none = voiceSessionLink(null);
  assert.notEqual(held.label, none.label, 'the two states must be visibly distinct');
  assert.notEqual(held.sessionHeld, none.sessionHeld);
});