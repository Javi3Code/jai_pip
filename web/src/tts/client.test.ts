// Unit test for the thin same-origin TTS client (PIP-09 T1, S4 honesty).
// The fetch implementation is injected; the audio device is never touched.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { requestSpeech } from './client.ts';

const WAV_BYTES = new Uint8Array([0x52, 0x49, 0x46, 0x46, 0x01, 0x02, 0x03, 0x04]);

function wavResponse(status = 200): Response {
  return new Response(WAV_BYTES.slice(), {
    status,
    headers: { 'Content-Type': 'audio/wav' },
  });
}

test('success: HTTP 200 audio/wav resolves with the wav bytes', async () => {
  const result = await requestSpeech('hola', async (input, init) => {
    assert.equal(input, '/api/tts');
    assert.equal(init?.method, 'POST');
    assert.deepEqual(JSON.parse(String(init?.body)), { text: 'hola' });
    return wavResponse(200);
  });
  assert.equal(result.ok, true);
  if (result.ok) {
    assert.deepEqual(Array.from(new Uint8Array(result.wav)), Array.from(WAV_BYTES));
  }
});

test('non-2xx with the bridge failure JSON reports an honest tts failure', async () => {
  const result = await requestSpeech('hola', async () =>
    new Response(
      JSON.stringify({ ok: false, error: 'tts upstream unreachable', exitCode: 2 }),
      { status: 502, headers: { 'Content-Type': 'application/json' } },
    ),
  );
  assert.equal(result.ok, false);
  if (!result.ok) {
    assert.match(result.error, /tts/, 'the failing component must be named');
    assert.match(result.error, /tts upstream unreachable/);
    assert.equal(result.exitCode, 2);
  }
});

test('non-2xx without a JSON body still reports honestly with the status', async () => {
  const result = await requestSpeech('hola', async () =>
    new Response('bad gateway', { status: 502 }),
  );
  assert.equal(result.ok, false);
  if (!result.ok) {
    assert.match(result.error, /tts/);
    assert.match(result.error, /502/);
    assert.equal(result.exitCode, 2);
  }
});

test('transport error is reported honestly, naming /api/tts', async () => {
  const result = await requestSpeech('hola', async () => {
    throw new Error('connection refused');
  });
  assert.equal(result.ok, false);
  if (!result.ok) {
    assert.match(result.error, /tts/);
    assert.match(result.error, /connection refused/);
    assert.equal(result.exitCode, 2);
  }
});

test('an empty audio body is never a fake success', async () => {
  const result = await requestSpeech('hola', async () =>
    new Response(null, { status: 200, headers: { 'Content-Type': 'audio/wav' } }),
  );
  assert.equal(result.ok, false);
  if (!result.ok) {
    assert.match(result.error, /tts/);
    assert.equal(result.exitCode, 2);
  }
});