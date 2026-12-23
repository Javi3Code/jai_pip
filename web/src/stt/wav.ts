/**
 * Pure WAV encoder (PIP-08 T1, S1/S3 contract).
 *
 * The host has no ffmpeg/sox, so the browser must emit the 16 kHz mono
 * 16-bit PCM wav itself. This module is PURE: no DOM, no fetch, no mic —
 * synthetic Float32 samples in, wav bytes out, so every branch is testable
 * with node:test.
 *
 * The output is always a 16 kHz mono 16-bit PCM wav: when the captured
 * sample rate differs from 16 kHz the samples are linearly resampled first
 * (the frozen API contract: "16 kHz mono 16-bit PCM").
 */

/** The contract's fixed output sample rate (Hz). */
export const STT_SAMPLE_RATE = 16000;

/** Clamp a sample to [-1, 1]; NaN (a dropped buffer) becomes silence. */
function clampSample(v: number): number {
  if (!Number.isFinite(v)) return 0;
  return v < -1 ? -1 : v > 1 ? 1 : v;
}

/** Linear-interpolation resample of `samples` from `sourceRate` to 16 kHz. */
function resampleTo16k(samples: Float32Array, sourceRate: number): Float32Array {
  if (sourceRate === STT_SAMPLE_RATE) return samples;
  const outLength = Math.max(0, Math.round((samples.length * STT_SAMPLE_RATE) / sourceRate));
  const out = new Float32Array(outLength);
  const last = samples.length - 1;
  for (let i = 0; i < outLength; i++) {
    const pos = (i * sourceRate) / STT_SAMPLE_RATE;
    const lo = Math.min(Math.floor(pos), last);
    const hi = Math.min(lo + 1, last);
    const frac = pos - lo;
    out[i] = samples[lo] * (1 - frac) + samples[hi] * frac;
  }
  return out;
}

/**
 * Encode mono samples as a 16 kHz mono 16-bit PCM wav (44-byte RIFF/WAVE
 * header + little-endian PCM payload). `sampleRate` is the rate the samples
 * were captured at; anything else is resampled to 16 kHz. Throws RangeError
 * on a non-positive or non-finite sample rate — an invalid rate is never
 * silently baked into a header.
 */
export function encodeWav(samples: Float32Array, sampleRate: number): Uint8Array {
  if (!Number.isFinite(sampleRate) || sampleRate <= 0) {
    throw new RangeError(
      `encodeWav: sample rate must be a positive finite number, got ${sampleRate}`,
    );
  }

  const pcm = resampleTo16k(samples, sampleRate);
  const dataBytes = pcm.length * 2;
  const buf = new Uint8Array(44 + dataBytes);
  const view = new DataView(buf.buffer);

  // RIFF/WAVE header.
  const fourcc = (offset: number, text: string) => {
    for (let i = 0; i < 4; i++) buf[offset + i] = text.charCodeAt(i);
  };
  fourcc(0, 'RIFF');
  view.setUint32(4, 36 + dataBytes, true);
  fourcc(8, 'WAVE');
  fourcc(12, 'fmt ');
  view.setUint32(16, 16, true); // fmt chunk size
  view.setUint16(20, 1, true); // audio format: PCM
  view.setUint16(22, 1, true); // channels: mono
  view.setUint32(24, STT_SAMPLE_RATE, true);
  view.setUint32(28, STT_SAMPLE_RATE * 2, true); // byte rate
  view.setUint16(32, 2, true); // block align
  view.setUint16(34, 16, true); // bits per sample
  fourcc(36, 'data');
  view.setUint32(40, dataBytes, true);

  // 16-bit little-endian PCM payload, clamped to the signed range.
  for (let i = 0; i < pcm.length; i++) {
    const v = clampSample(pcm[i]);
    const encoded = v < 0 ? Math.round(v * 32768) : Math.round(v * 32767);
    view.setInt16(44 + i * 2, encoded, true);
  }

  return buf;
}
