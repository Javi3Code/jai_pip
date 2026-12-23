// Unit tests for the pure wav encoder (PIP-08 T1, S1/S3 contract).
// The browser must emit 16 kHz mono 16-bit PCM wav itself (the host has no
// ffmpeg/sox), so encodeWav is pure: no DOM, no fetch, synthetic samples only.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { encodeWav } from './wav.ts';

/** Read a little-endian uint16 at byte offset. */
function u16(buf: Uint8Array, offset: number): number {
  return buf[offset] | (buf[offset + 1] << 8);
}

/** Read a little-endian uint32 at byte offset. */
function u32(buf: Uint8Array, offset: number): number {
  return (buf[offset] | (buf[offset + 1] << 8) | (buf[offset + 2] << 16)) + buf[offset + 3] * 0x1000000;
}

/** Assert the 44-byte RIFF/WAVE header describes 16 kHz mono 16-bit PCM. */
function assertWavHeader(buf: Uint8Array, dataBytes: number) {
  const fourcc = (offset: number) =>
    String.fromCharCode(buf[offset], buf[offset + 1], buf[offset + 2], buf[offset + 3]);
  assert.equal(fourcc(0), 'RIFF');
  assert.equal(u32(buf, 4), 36 + dataBytes, 'RIFF chunk size');
  assert.equal(fourcc(8), 'WAVE');
  assert.equal(fourcc(12), 'fmt ');
  assert.equal(u32(buf, 16), 16, 'fmt chunk size');
  assert.equal(u16(buf, 20), 1, 'audio format must be PCM (1)');
  assert.equal(u16(buf, 22), 1, 'channel count must be 1 (mono)');
  assert.equal(u32(buf, 24), 16000, 'sample rate must be 16000');
  assert.equal(u32(buf, 28), 32000, 'byte rate must be 16000 * 2');
  assert.equal(u16(buf, 32), 2, 'block align must be 2');
  assert.equal(u16(buf, 34), 16, 'bits per sample must be 16');
  assert.equal(fourcc(36), 'data');
  assert.equal(u32(buf, 40), dataBytes, 'data chunk size');
}

test('empty input still produces a valid 44-byte 16 kHz mono 16-bit header', () => {
  const wav = encodeWav(new Float32Array(0), 16000);
  assert.equal(wav.length, 44);
  assertWavHeader(wav, 0);
});

test('16 kHz input passes through untouched with a correct header', () => {
  const samples = new Float32Array([0, 0.5, -0.5, 1, -1]);
  const wav = encodeWav(samples, 16000);
  assert.equal(wav.length, 44 + samples.length * 2);
  assertWavHeader(wav, samples.length * 2);
  // 16-bit little-endian PCM payloads.
  assert.equal(u16(wav, 44), 0);
  assert.equal(u16(wav, 46), 16384); // 0.5 -> +16384
  assert.equal(u16(wav, 48), 49152); // -0.5 -> -16384 as uint16 (0xC000)
  assert.equal(u16(wav, 50), 32767); // 1.0 -> 32767
  assert.equal(u16(wav, 52), 32768); // -1.0 -> -32768 as uint16 (0x8000)
});

test('samples are clamped to the 16-bit range and NaN becomes silence', () => {
  const samples = new Float32Array([1.5, -2, NaN]);
  const wav = encodeWav(samples, 16000);
  assert.equal(wav.length, 44 + 6);
  assertWavHeader(wav, 6);
  assert.equal(u16(wav, 44), 32767); // 1.5 clamps to 1.0
  assert.equal(u16(wav, 46), 32768); // -2 clamps to -1.0
  assert.equal(u16(wav, 48), 0); // NaN is silence, never garbage
});

test('48 kHz input is resampled to 16 kHz (one third the samples)', () => {
  // 0.1 s at 48 kHz -> 0.1 s at 16 kHz = 1600 samples.
  const source = new Float32Array(4800);
  for (let i = 0; i < source.length; i++) source[i] = i / (source.length - 1); // 0..1 ramp
  const wav = encodeWav(source, 48000);
  assert.equal(wav.length, 44 + 1600 * 2);
  assertWavHeader(wav, 1600 * 2);
  // Linear interpolation keeps the ramp monotonic and inside the range.
  let previous = -1;
  for (let i = 0; i < 1600; i++) {
    const value = u16(wav, 44 + i * 2);
    const signed = value > 32767 ? value - 65536 : value;
    assert.ok(signed >= previous, `sample ${i} must not go backwards on a ramp`);
    previous = signed;
    assert.ok(signed <= 32767 && signed >= -32768);
  }
  // The ramp ends near full scale.
  const last = u16(wav, 44 + 1599 * 2);
  assert.ok(last > 32000, `last resampled sample near full scale, got ${last}`);
});

test('a non-positive or non-finite sample rate is rejected', () => {
  const samples = new Float32Array([0.1]);
  assert.throws(() => encodeWav(samples, 0), RangeError);
  assert.throws(() => encodeWav(samples, -16000), RangeError);
  assert.throws(() => encodeWav(samples, NaN), RangeError);
});
