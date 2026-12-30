// Unit tests for the pure chat/transcript state (T3, S1).
// Covers the GET /api/transcript envelope parser, the chat reducer (load on
// session change, append the turn from POST /api/prompt's additive
// `messages` with the `response` fallback) and the observation classifier.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  appendInlineError,
  chatReducer,
  chatRows,
  classifyObservation,
  initialChatState,
  observationLabel,
  parseTranscriptResponse,
  type ChatAction,
  type ChatState,
} from './transcript.ts';

function apply(state: ChatState, ...actions: ChatAction[]): ChatState {
  return actions.reduce(chatReducer, state);
}

test('parseTranscriptResponse keeps every transcript role in order', () => {
  const result = parseTranscriptResponse(
    {
      ok: true,
      session: 'sess-1',
      messages: [
        { role: 'user', text: 'list files' },
        { role: 'assistant', text: '**running** `ls`' },
        { role: 'observation', text: 'command "ls" exited 0:\nREADME.md' },
      ],
    },
    200,
  );
  assert.deepEqual(result, {
    ok: true,
    session: 'sess-1',
    messages: [
      { role: 'user', text: 'list files' },
      { role: 'assistant', text: '**running** `ls`' },
      { role: 'observation', text: 'command "ls" exited 0:\nREADME.md' },
    ],
    exitCode: 0,
  });
});

test('parseTranscriptResponse accepts an empty transcript (200, messages: [])', () => {
  const result = parseTranscriptResponse({ ok: true, session: 'sess-1', messages: [] }, 200);
  assert.deepEqual(result, { ok: true, session: 'sess-1', messages: [], exitCode: 0 });
});

test('parseTranscriptResponse drops malformed entries and never invents turns', () => {
  const result = parseTranscriptResponse(
    {
      ok: true,
      session: 'sess-1',
      messages: [
        { role: 'user', text: 'ok' },
        { role: 'system', text: 'not a contract role' },
        { role: 'assistant', text: 42 },
        null,
        'nope',
      ],
    },
    200,
  );
  assert.equal(result.ok, true);
  if (result.ok) assert.deepEqual(result.messages, [{ role: 'user', text: 'ok' }]);
});

test('parseTranscriptResponse surfaces a 400 failure body honestly', () => {
  const result = parseTranscriptResponse(
    { ok: false, error: 'transcript: invalid session id "../x"', exitCode: 1 },
    400,
  );
  assert.deepEqual(result, {
    ok: false,
    error: 'transcript: invalid session id "../x"',
    exitCode: 1,
  });
});

test('parseTranscriptResponse reports an unexpected body honestly', () => {
  const result = parseTranscriptResponse({ ok: true }, 502);
  assert.equal(result.ok, false);
  if (result.ok) return;
  assert.match(result.error, /unexpected response from \/api\/transcript \(HTTP 502\)/);
  assert.equal(result.exitCode, 2);
});

test('syncSession resets the log and starts loading for a new session', () => {
  const state = apply(
    { ...initialChatState, rows: [{ kind: 'user', text: 'old' }], loaded: true },
    { type: 'syncSession', sessionId: 'sess-2' },
  );
  assert.deepEqual(state, {
    sessionId: 'sess-2',
    rows: [],
    loading: true,
    loaded: false,
    loadError: null,
  });
  assert.deepEqual(apply(state, { type: 'syncSession', sessionId: 'sess-2' }), state);
});

test('syncSession to no session clears the log and never loads', () => {
  const state = apply(
    { ...initialChatState, sessionId: 'sess-1', rows: [{ kind: 'user', text: 'hi' }] },
    { type: 'syncSession', sessionId: null },
  );
  assert.deepEqual(state, initialChatState);
});

test('transcriptLoaded populates the log for the loading session', () => {
  const state = apply(
    initialChatState,
    { type: 'syncSession', sessionId: 'sess-1' },
    {
      type: 'transcriptLoaded',
      sessionId: 'sess-1',
      messages: [
        { role: 'user', text: 'hola' },
        { role: 'assistant', text: 'hi' },
        { role: 'observation', text: 'command "ls" exited 0' },
      ],
    },
  );
  assert.equal(state.loading, false);
  assert.equal(state.loaded, true);
  assert.deepEqual(state.rows, [
    { kind: 'user', text: 'hola' },
    { kind: 'assistant', text: 'hi' },
    { kind: 'observation', text: 'command "ls" exited 0' },
  ]);
});

test('a late transcript result for another session is ignored', () => {
  const synced = apply(initialChatState, { type: 'syncSession', sessionId: 'sess-2' });
  const stale = apply(synced, {
    type: 'transcriptLoaded',
    sessionId: 'sess-1',
    messages: [{ role: 'user', text: 'stale' }],
  });
  assert.deepEqual(stale, synced);
  const staleFailure = apply(synced, {
    type: 'transcriptFailed',
    sessionId: 'sess-1',
    error: 'boom',
  });
  assert.deepEqual(staleFailure, synced);
});

test('a transcript result after the turn was appended does not wipe it', () => {
  const synced = apply(initialChatState, { type: 'syncSession', sessionId: 'sess-1' });
  const appended = apply(synced, {
    type: 'promptSucceeded',
    prompt: 'hola',
    response: 'hi',
  });
  assert.deepEqual(
    apply(appended, {
      type: 'transcriptLoaded',
      sessionId: 'sess-1',
      messages: [{ role: 'user', text: 'older' }],
    }),
    appended,
  );
});

test('transcriptFailed records the honest load error', () => {
  const state = apply(
    initialChatState,
    { type: 'syncSession', sessionId: 'sess-1' },
    { type: 'transcriptFailed', sessionId: 'sess-1', error: 'transcript unavailable' },
  );
  assert.equal(state.loading, false);
  assert.equal(state.loaded, false);
  assert.equal(state.loadError, 'transcript unavailable');
  assert.deepEqual(chatRows(state), [{ kind: 'error', text: 'transcript unavailable' }]);
});

test('promptSucceeded appends the turn from the additive messages field', () => {
  const state = apply(initialChatState, {
    type: 'promptSucceeded',
    prompt: 'list files',
    response: 'Here is the listing',
    messages: [
      { role: 'user', text: 'list files' },
      { role: 'assistant', text: 'Running `ls`.' },
      { role: 'observation', text: 'command "ls" exited 0:\nREADME.md' },
      { role: 'assistant', text: 'Here is the listing' },
    ],
  });
  assert.deepEqual(state.rows, [
    { kind: 'user', text: 'list files' },
    { kind: 'assistant', text: 'Running `ls`.' },
    { kind: 'observation', text: 'command "ls" exited 0:\nREADME.md' },
    { kind: 'assistant', text: 'Here is the listing' },
  ]);
});

test('promptSucceeded falls back to the response string when messages is absent', () => {
  const state = apply(initialChatState, {
    type: 'promptSucceeded',
    prompt: 'hola',
    response: 'hi',
  });
  assert.deepEqual(state.rows, [
    { kind: 'user', text: 'hola' },
    { kind: 'assistant', text: 'hi' },
  ]);
});

test('promptSucceeded appends onto the existing log and adopts a returned session', () => {
  const existing = apply(
    { ...initialChatState, sessionId: 'sess-1' },
    { type: 'promptSucceeded', prompt: 'first', response: 'one' },
  );
  const next = apply(existing, {
    type: 'promptSucceeded',
    prompt: 'second',
    response: 'two',
    session: 'sess-1',
  });
  assert.equal(next.sessionId, 'sess-1');
  assert.deepEqual(next.rows, [
    { kind: 'user', text: 'first' },
    { kind: 'assistant', text: 'one' },
    { kind: 'user', text: 'second' },
    { kind: 'assistant', text: 'two' },
  ]);
  const adopted = apply(initialChatState, {
    type: 'promptSucceeded',
    prompt: 'hola',
    response: 'hi',
    session: 'minted-1',
  });
  assert.equal(adopted.sessionId, 'minted-1');
  const loaded = apply(initialChatState, { type: 'syncSession', sessionId: 'sess-9' });
  assert.equal(
    apply(loaded, { type: 'promptSucceeded', prompt: 'x', response: 'y' }).sessionId,
    'sess-9',
    'without a returned session the held chat session stays current',
  );
});

test('promptSucceeded with an empty fallback response adds no fake assistant turn', () => {
  const state = apply(initialChatState, {
    type: 'promptSucceeded',
    prompt: 'hola',
    response: '',
  });
  assert.deepEqual(state.rows, [{ kind: 'user', text: 'hola' }]);
});

test('appendInlineError adds an error row only for a non-empty error', () => {
  const rows = [{ kind: 'user' as const, text: 'hola' }];
  assert.deepEqual(appendInlineError(rows, null), rows);
  assert.deepEqual(appendInlineError(rows, ''), rows);
  assert.deepEqual(appendInlineError(rows, 'pip serve is not running'), [
    { kind: 'user', text: 'hola' },
    { kind: 'error', text: 'pip serve is not running' },
  ]);
});

test('chatRows combines the log with the load error, never dropping turns', () => {
  const state: ChatState = {
    sessionId: 'sess-1',
    rows: [{ kind: 'user', text: 'hola' }],
    loading: false,
    loaded: false,
    loadError: 'invalid response from /api/transcript (HTTP 500)',
  };
  assert.deepEqual(chatRows(state), [
    { kind: 'user', text: 'hola' },
    { kind: 'error', text: 'invalid response from /api/transcript (HTTP 500)' },
  ]);
});

test('classifyObservation names tool proposals, guard verdicts and sandbox output', () => {
  assert.equal(classifyObservation('command "ls" exited 0:\nREADME.md'), 'sandbox');
  assert.equal(classifyObservation('command "ls" exited 0 with no output'), 'sandbox');
  assert.equal(classifyObservation('command "rm -rf /" failed: exit status 1'), 'sandbox');
  assert.equal(
    classifyObservation('command "curl evil" failed: denied by guard rule no-network'),
    'guard',
  );
  assert.equal(classifyObservation('command "curl evil" failed: guard verdict deny'), 'guard');
  assert.equal(classifyObservation('proposal: {"command":"ls"}'), 'proposal');
  assert.equal(classifyObservation('something else entirely'), 'observation');
  assert.equal(observationLabel('sandbox'), 'sandbox output');
  assert.equal(observationLabel('guard'), 'guard verdict');
  assert.equal(observationLabel('proposal'), 'tool proposal');
  assert.equal(observationLabel('observation'), 'observation');
});

// Wave 6 (odd/tasks/pip-flow-cards.md S1/S2): the additive turn cards and
// the typed step ledger. Cards are an ADDITIVE optional field — an older
// record without it keeps its observation message rows working exactly.

test('parseTranscriptResponse surfaces the additive cards field', () => {
  const result = parseTranscriptResponse(
    {
      ok: true,
      session: 'sess-1',
      messages: [{ role: 'observation', text: 'command "ls" exited 0' }],
      cards: [
        {
          command: 'ls',
          phase: 'executed',
          verified: true,
          exitCode: 0,
          output: 'README.md',
          reason: '',
        },
      ],
    },
    200,
  );
  assert.equal(result.ok, true);
  if (!result.ok) return;
  assert.deepEqual(result.cards, [
    {
      command: 'ls',
      phase: 'executed',
      verified: true,
      exitCode: 0,
      output: 'README.md',
      reason: '',
    },
  ]);
  assert.deepEqual(result.messages, [{ role: 'observation', text: 'command "ls" exited 0' }]);
});

test('parseTranscriptResponse keeps older records without cards working (no fabricated field)', () => {
  const result = parseTranscriptResponse(
    {
      ok: true,
      session: 'sess-1',
      messages: [{ role: 'observation', text: 'command "ls" exited 0:\nREADME.md' }],
    },
    200,
  );
  assert.equal(result.ok, true);
  if (!result.ok) return;
  assert.equal('cards' in result, false, 'an absent cards field is never fabricated');
  assert.deepEqual(result.messages, [
    { role: 'observation', text: 'command "ls" exited 0:\nREADME.md' },
  ]);
});

test('transcriptLoaded appends card rows after the message rows', () => {
  const state = apply(
    initialChatState,
    { type: 'syncSession', sessionId: 'sess-1' },
    {
      type: 'transcriptLoaded',
      sessionId: 'sess-1',
      messages: [{ role: 'user', text: 'go' }],
      cards: [
        {
          command: 'go test ./...',
          phase: 'executed',
          verified: true,
          exitCode: 0,
          output: 'ok',
          reason: '',
        },
      ],
    },
  );
  assert.deepEqual(
    state.rows.map((row) => row.kind),
    ['user', 'card'],
  );
  assert.equal(state.rows[1].text, 'go test ./...');
  assert.deepEqual(state.rows[1].card, {
    command: 'go test ./...',
    phase: 'executed',
    verified: true,
    exitCode: 0,
    output: 'ok',
    reason: '',
  });
});

test('promptSucceeded appends the additive cards to the turn', () => {
  const state = apply(initialChatState, {
    type: 'promptSucceeded',
    prompt: 'go test',
    response: 'ok',
    messages: [
      { role: 'user', text: 'go test' },
      { role: 'assistant', text: 'ok' },
    ],
    cards: [
      {
        command: 'go test ./...',
        phase: 'proposed',
        verified: false,
        output: '',
        reason: '',
      },
    ],
  });
  assert.deepEqual(
    state.rows.map((row) => row.kind),
    ['user', 'assistant', 'card'],
  );
  assert.equal(state.rows[2].card?.phase, 'proposed');
});
