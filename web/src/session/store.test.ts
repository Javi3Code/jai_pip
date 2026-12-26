// Unit tests for the pure client-side session store.
// The store holds the CURRENT session id and a per-session draft so typing
// in one session is never lost when switching (B7: sessions independent,
// contexts never mix). Pure state — no DOM, no fetch.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { currentDraft, initialSessionState, sessionReducer, type SessionStoreState } from './store.ts';

/** Helper: apply a sequence of actions and return the final state. */
function apply(state: SessionStoreState, ...actions: Parameters<typeof sessionReducer>[1][]): SessionStoreState {
  return actions.reduce(sessionReducer, state);
}

test('initial state holds no session and an empty draft', () => {
  assert.equal(initialSessionState.currentId, null);
  assert.deepEqual(initialSessionState.drafts, {});
  assert.equal(currentDraft(initialSessionState), '');
});

test('newSession adopts a freshly minted id', () => {
  const next = apply(initialSessionState, { type: 'newSession', id: 'sess-a' });
  assert.equal(next.currentId, 'sess-a');
  assert.equal(currentDraft(next), '', 'a fresh session starts with an empty draft');
});

test('newSession rejects an invalid id and changes nothing', () => {
  for (const bad of ['', '.', '..', 'a/b', 'a\\b']) {
    assert.deepEqual(
      apply(initialSessionState, { type: 'newSession', id: bad }),
      initialSessionState,
      `invalid id ${JSON.stringify(bad)} must never be adopted`,
    );
  }
});

test('newSession with the id already current is a no-op', () => {
  const held = apply(initialSessionState, { type: 'newSession', id: 'sess-a' });
  assert.deepEqual(apply(held, { type: 'newSession', id: 'sess-a' }), held);
});

test('adoptSession adopts an existing session id (continue)', () => {
  const next = apply(initialSessionState, { type: 'adoptSession', id: 'sess-old' });
  assert.equal(next.currentId, 'sess-old');
});

test('adoptSession rejects an invalid id and changes nothing', () => {
  assert.deepEqual(
    apply(initialSessionState, { type: 'adoptSession', id: '../escape' }),
    initialSessionState,
  );
});

test('draft targets the current session; with no session it uses the no-session draft', () => {
  const noSession = apply(initialSessionState, { type: 'draft', text: 'typing before any session' });
  assert.equal(currentDraft(noSession), 'typing before any session');

  const withSession = apply(noSession, { type: 'newSession', id: 'sess-a' });
  assert.equal(currentDraft(withSession), '', 'a new session does not inherit the no-session draft');
  const typed = apply(withSession, { type: 'draft', text: 'work on sess-a' });
  assert.equal(currentDraft(typed), 'work on sess-a');
});

test('switching sessions preserves each session draft — contexts never mix', () => {
  // Type in the no-session draft, then in two named sessions, then switch.
  let state = apply(initialSessionState, { type: 'draft', text: 'none' });
  state = apply(state, { type: 'newSession', id: 'sess-a' }, { type: 'draft', text: 'draft-a' });
  state = apply(state, { type: 'newSession', id: 'sess-b' }, { type: 'draft', text: 'draft-b' });
  assert.equal(currentDraft(state), 'draft-b');

  // Switch back to sess-a: its draft is intact, sess-b's is untouched.
  state = apply(state, { type: 'adoptSession', id: 'sess-a' });
  assert.equal(currentDraft(state), 'draft-a');
  state = apply(state, { type: 'adoptSession', id: 'sess-b' });
  assert.equal(currentDraft(state), 'draft-b');
});

test('discardSession forgets the session draft', () => {
  const state = apply(
    initialSessionState,
    { type: 'newSession', id: 'sess-a' },
    { type: 'draft', text: 'kept until discarded' },
  );
  const next = apply(state, { type: 'discardSession', id: 'sess-a' });
  assert.equal(next.currentId, null, 'discarding the current session falls back to no session');
  assert.equal(currentDraft(next), '', 'the discarded session draft is gone (residues deleted)');
});

test('discardSession of a non-current session leaves the current one untouched', () => {
  const state = apply(
    initialSessionState,
    { type: 'newSession', id: 'sess-a' },
    { type: 'draft', text: 'draft-a' },
    { type: 'newSession', id: 'sess-b' },
    { type: 'draft', text: 'draft-b' },
  );
  const next = apply(state, { type: 'discardSession', id: 'sess-a' });
  assert.equal(next.currentId, 'sess-b');
  assert.equal(currentDraft(next), 'draft-b');
});

test('discardSession of an unknown session is a no-op', () => {
  const state = apply(initialSessionState, { type: 'newSession', id: 'sess-a' });
  assert.deepEqual(apply(state, { type: 'discardSession', id: 'never-existed' }), state);
});

// E1-b: adopting the server-minted session id returned by POST /api/prompt.
test('adoptServerSession adopts a server-minted id with the sent draft', () => {
  const typed = apply(initialSessionState, { type: 'draft', text: 'fix the build' });
  const next = apply(typed, { type: 'adoptServerSession', id: 'sess-minted', draft: 'fix the build' });
  assert.equal(next.currentId, 'sess-minted');
  assert.equal(currentDraft(next), 'fix the build', 'the draft moves to the adopted session');
  assert.equal(next.drafts[''], undefined, 'the no-session draft is not left behind');
});

test('adoptServerSession rejects an invalid id and changes nothing', () => {
  const typed = apply(initialSessionState, { type: 'draft', text: 'x' });
  for (const bad of ['', '.', '..', 'a/b', 'a\\b']) {
    assert.deepEqual(
      apply(typed, { type: 'adoptServerSession', id: bad, draft: 'x' }),
      typed,
      `invalid id ${JSON.stringify(bad)} must never be adopted`,
    );
  }
});

test('adoptServerSession with the id already current is a no-op', () => {
  const held = apply(initialSessionState, { type: 'newSession', id: 'sess-a' });
  assert.deepEqual(apply(held, { type: 'adoptServerSession', id: 'sess-a', draft: 'x' }), held);
});

test('adoptServerSession never swaps a held session out from under the UI', () => {
  const held = apply(initialSessionState, { type: 'newSession', id: 'sess-a' });
  const next = apply(held, { type: 'adoptServerSession', id: 'sess-b', draft: 'x' });
  assert.equal(next.currentId, 'sess-a', 'the held session is never replaced');
  assert.equal(currentDraft(next), '');
});