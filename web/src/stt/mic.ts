/**
 * Thin mic-capture adapter (PIP-08 T1).
 *
 * The ONLY place the STT gadget touches the DOM media APIs: getUserMedia +
 * AudioContext, collecting Float32 chunks until the capture is stopped. The
 * pure parts (wav encoding, capture lifecycle) live in ./wav.ts and
 * ./capture.ts and are unit-tested; this adapter is wiring and is exercised
 * end-to-end by the T3 e2e with fake media devices, not by unit tests.
 */

/** A live mic capture session. */
export interface MicSession {
  /** The AudioContext sample rate the samples were captured at (Hz). */
  readonly sampleRate: number;
  /** Stop the mic and resolve with everything captured so far. */
  stop(): Promise<Float32Array>;
}

/**
 * Open the microphone and start collecting samples. Rejects when the mic is
 * denied or unavailable — the caller turns that into an honest `mic` failure
 * (S4: never a silent fallback).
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
  processor.onaudioprocess = (e: AudioProcessingEvent) => {
    chunks.push(new Float32Array(e.inputBuffer.getChannelData(0)));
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

  return { sampleRate: ctx.sampleRate, stop };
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
