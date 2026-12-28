// Unit test for the thin same-origin TTS client.
// The fetch implementation is injected; the audio device is never touched.
//
// Content-type honesty rule under test: a 200 body is only treated as wav
// bytes when the response Content-Type is the audio/wav MIME (parameters
// allowed) or its registered alias audio/x-wav. Anything else — JSON, HTML,
// a missing Content-Type — must become a named honest tts failure and never
// be handed back as audio.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { requestSpeech } from './client.ts';

const WAV_BYTES = new Uint8Array([0x52, 0x49, 0x46, 0x46, 0x01, 0x02, 0x03, 0x04]);

function wavResponse(status = 200, contentType = 'audio/wav'): Response {
  return new Response(WAV_BYTES.slice(), {
    status,
    headers: { 'Content-Type': contentType },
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

test('200 with a JSON content type is rejected honestly, never as audio', async () => {
  const result = await requestSpeech('hola', async () =>
    new Response(JSON.stringify({ ok: true, error: 'not audio' }), {
      status: 200,
      headers: { 'Content-Type': 'application/json' },
    }),
  );
  assert.equal(result.ok, false);
  if (!result.ok) {
    assert.match(result.error, /tts/);
    assert.match(result.error, /content type/i);
    assert.match(result.error, /application\/json/);
    assert.match(result.error, /audio\/wav/);
    assert.equal(result.exitCode, 2);
  }
});

test('200 with an HTML content type is rejected honestly', async () => {
  const result = await requestSpeech('hola', async () =>
    new Response('<html>gateway</html>', {
      status: 200,
      headers: { 'Content-Type': 'text/html' },
    }),
  );
  assert.equal(result.ok, false);
  if (!result.ok) {
    assert.match(result.error, /tts/);
    assert.match(result.error, /content type/i);
    assert.match(result.error, /text\/html/);
    assert.equal(result.exitCode, 2);
  }
});

test('200 without a Content-Type is rejected honestly', async () => {
  const result = await requestSpeech('hola', async () =>
    new Response(WAV_BYTES.slice(), { status: 200 }),
  );
  assert.equal(result.ok, false);
  if (!result.ok) {
    assert.match(result.error, /tts/);
    assert.match(result.error, /content type/i);
    assert.match(result.error, /audio\/wav/);
    assert.equal(result.exitCode, 2);
  }
});

test('200 with the audio/x-wav alias and parameters is still accepted', async () => {
  for (const contentType of ['audio/x-wav', 'audio/wav; charset=binary']) {
    const result = await requestSpeech('hola', async () => wavResponse(200, contentType));
    assert.equal(result.ok, true, `${contentType} must be accepted as wav`);
    if (result.ok) {
      assert.deepEqual(Array.from(new Uint8Array(result.wav)), Array.from(WAV_BYTES));
    }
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