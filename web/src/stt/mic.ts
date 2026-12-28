/**
 * Thin mic-capture adapter.
 *
 * The ONLY place the STT gadget touches the DOM media APIs: getUserMedia +
 * AudioContext, collecting Float32 chunks until the capture is stopped. The
 * pure parts (wav encoding, capture lifecycle) live in ./wav.ts and
 * ./capture.ts and are unit-tested; this adapter's DOM wiring is exercised
 * end-to-end by e2e tests with fake media devices, and its capture
 * behaviour (chunk collection, level, the honest capture guard) by
 * ./mic.test.ts with a fake DOM harness.
 *
 * Honest capture guard: a capture that never produced audio — no audio
 * callback at all, or pure digital silence from a dead/denied source — is
 * an honest mic failure, never a silent wav delivered as a "success" (the
 * bridge would answer ok:true with an empty transcript and open an empty
 * shell with no error — the fake-media simulation failure S4 fixes).
 */

import { bufferRms, normalizeLevel, stepLevel } from '../mascot/listen.ts';

/** A live mic capture session. */
export interface MicSession {
  /** The AudioContext sample rate the samples were captured at (Hz). */
  readonly sampleRate: number;
  /**
   * Stop the mic and resolve with everything captured so far. Rejects when
   * the capture produced no audio (no callback fired, or pure digital
   * silence) so the caller surfaces an honest `mic` failure.
   */
  stop(): Promise<Float32Array>;
  /**
   * Current real input level 0..1 (RMS normalized and smoothed by the pure
   * helpers in ../mascot/listen.ts); 0 when silent or before any chunk.
   */
  level(): number;
}

/**
 * True when every captured sample is exactly zero: pure digital silence —
 * a dead, denied or file-less capture source, never a human voice. A real
 * microphone always carries some noise, so exact zeros across a whole
 * capture mean the audio path produced nothing.
 */
function isPureDigitalSilence(samples: Float32Array): boolean {
  for (let i = 0; i < samples.length; i++) {
    if (samples[i] !== 0) return false;
  }
  return true;
}

/**
 * Open the microphone and start collecting samples. Rejects when the mic is
 * denied or unavailable — the caller turns that into an honest `mic` failure
 * (never a silent fallback).
 */
export async function startMicCapture(): Promise<MicSession> {
  if (!navigator.mediaDevices?.getUserMedia) {
    throw new Error('getUserMedia is not supported in this browser');
  }
  const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
  const ctx = new AudioContext();
  const source = ctx.createMediaStreamSource(stream);
  const processor = ctx.createScriptProcessor(4096, 1, 1);

  const chunks: Float32Array[] = [];
  let currentLevel = 0;
  processor.onaudioprocess = (e: AudioProcessingEvent) => {
    const data = e.inputBuffer.getChannelData(0);
    chunks.push(new Float32Array(data));
    // Real level derived from the captured input (never a fake meter): RMS
    // normalized and attack/release smoothed with the chunk duration.
    const dt = data.length / ctx.sampleRate;
    currentLevel = stepLevel(currentLevel, normalizeLevel(bufferRms(data)), dt);
  };
  source.connect(processor);
  // The processor must reach a destination for its callback to fire.
  processor.connect(ctx.destination);

  let stopped = false;
  const stop = (): Promise<Float32Array> => {
    if (stopped) return Promise.resolve(concatChunks(chunks));
    stopped = true;
    processor.onaudioprocess = null;
    processor.disconnect();
    source.disconnect();
    for (const track of stream.getTracks()) track.stop();
    const samples = concatChunks(chunks);
    return ctx.close().then(() => {
      // Honest capture guard: a capture that never produced audio is a mic
      // failure the caller surfaces honestly — never a silent wav delivered
      // as a "success" the bridge transcribes into an empty transcript.
      if (chunks.length === 0) {
        throw new Error('no audio was captured: the microphone never produced an audio buffer');
      }
      if (isPureDigitalSilence(samples)) {
        throw new Error('no audio was captured: the microphone delivered pure digital silence');
      }
      return samples;
    });
  };

  return {
    sampleRate: ctx.sampleRate,
    stop,
    level: () => currentLevel,
  };
}

function concatChunks(chunks: Float32Array[]): Float32Array {
  let total = 0;
  for (const c of chunks) total += c.length;
  const out = new Float32Array(total);
  let offset = 0;
  for (const c of chunks) {
    out.set(c, offset);
    offset += c.length;
  }
  return out;
}
