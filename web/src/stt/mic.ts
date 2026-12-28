/**
 * Thin mic-capture adapter.
 *
 * The ONLY place the STT gadget touches the DOM media APIs: getUserMedia +
 * AudioContext, collecting Float32 chunks until the capture is stopped. The
 * pure parts (wav encoding, capture lifecycle) live in ./wav.ts and
 * ./capture.ts and are unit-tested; this adapter is wiring and is exercised
 * end-to-end by e2e tests with fake media devices, not by unit tests.
 */

import { bufferRms, normalizeLevel, stepLevel } from '../mascot/listen.ts';

/** A live mic capture session. */
export interface MicSession {
  /** The AudioContext sample rate the samples were captured at (Hz). */
  readonly sampleRate: number;
  /** Stop the mic and resolve with everything captured so far. */
  stop(): Promise<Float32Array>;
  /**
   * Current real input level 0..1 (RMS normalized and smoothed by the pure
   * helpers in ../mascot/listen.ts); 0 when silent or before any chunk.
   */
  level(): number;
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
    return ctx.close().then(() => concatChunks(chunks));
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
