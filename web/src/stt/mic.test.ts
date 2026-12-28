// Unit tests for the thin mic-capture adapter.
//
// mic.ts is the ONLY STT module that touches the DOM media APIs, so these
// tests stub navigator/AudioContext with a minimal fake harness and drive
// the adapter through its public interface (startMicCapture -> level ->
// stop). The load-bearing behaviour is the honest capture guard: a capture
// that never produced audio — no callback at all, or pure digital silence
// from a dead/denied source — must fail honestly instead of delivering a
// silent wav that the bridge transcribes as an empty transcript (the
// fake-media simulation showed exactly that silent empty-shell failure).
import { test, afterEach } from 'node:test';
import assert from 'node:assert/strict';

import { startMicCapture } from './mic.ts';

/** A minimal onaudioprocess event: one input channel of samples. */
interface FakeAudioEvent {
  inputBuffer: { getChannelData(channel: number): Float32Array };
}

class FakeTrack {
  stopped = false;
  stop(): void {
    this.stopped = true;
  }
}

class FakeStream {
  readonly tracks: FakeTrack[];
  constructor(count: number) {
    this.tracks = Array.from({ length: count }, () => new FakeTrack());
  }
  getTracks(): FakeTrack[] {
    return this.tracks;
  }
}

class FakeNode {
  onaudioprocess: ((event: FakeAudioEvent) => void) | null = null;
  disconnected = false;
  connectedTo: unknown = null;
  connect(destination: unknown): void {
    this.connectedTo = destination;
  }
  disconnect(): void {
    this.disconnected = true;
  }
}

class FakeAudioContext {
  readonly sampleRate = 48000;
  readonly destination: object = {};
  closed = false;
  readonly source = new FakeNode();
  readonly processor = new FakeNode();
  constructor() {
    // Capture the instance the adapter actually constructs, so the harness
    // can fire its processor callbacks.
    lastCtx = this;
  }
  createMediaStreamSource(_stream: FakeStream): FakeNode {
    return this.source;
  }
  createScriptProcessor(
    _bufferSize: number,
    _channelsIn: number,
    _channelsOut: number,
  ): FakeNode {
    return this.processor;
  }
  async close(): Promise<void> {
    this.closed = true;
  }
}

let lastCtx: FakeAudioContext | null = null;
let currentStream: FakeStream | null = null;

const originalNavigator = Object.getOwnPropertyDescriptor(globalThis, 'navigator');
const originalAudioContext = Object.getOwnPropertyDescriptor(globalThis, 'AudioContext');

/** Install the fake DOM media globals. */
function installFakeDom(opts: { micDenied?: boolean; noMediaDevices?: boolean }): void {
  lastCtx = null;
  currentStream = new FakeStream(2);
  const mediaDevices = opts.noMediaDevices
    ? undefined
    : {
        getUserMedia: async (): Promise<FakeStream> => {
          if (opts.micDenied === true) throw new Error('Permission denied');
          return currentStream as FakeStream;
        },
      };
  Object.defineProperty(globalThis, 'navigator', {
    value: { mediaDevices },
    configurable: true,
    writable: true,
  });
  (globalThis as Record<string, unknown>).AudioContext = FakeAudioContext;
}

afterEach(() => {
  if (originalNavigator !== undefined) {
    Object.defineProperty(globalThis, 'navigator', originalNavigator);
  }
  if (originalAudioContext !== undefined) {
    Object.defineProperty(globalThis, 'AudioContext', originalAudioContext);
  } else {
    delete (globalThis as Record<string, unknown>).AudioContext;
  }
  lastCtx = null;
  currentStream = null;
});

/** Fire one onaudioprocess callback carrying the given samples. */
function fireAudio(samples: number[]): void {
  assert.ok(lastCtx !== null, 'the adapter must have constructed the fake AudioContext');
  const data = Float32Array.from(samples);
  const event: FakeAudioEvent = { inputBuffer: { getChannelData: () => data } };
  lastCtx.processor.onaudioprocess?.(event);
}

test('startMicCapture rejects honestly when getUserMedia is unavailable', async () => {
  installFakeDom({ noMediaDevices: true });
  await assert.rejects(() => startMicCapture(), /getUserMedia is not supported/);
});

test('startMicCapture propagates a denied microphone as an honest rejection', async () => {
  installFakeDom({ micDenied: true });
  await assert.rejects(() => startMicCapture(), /Permission denied/);
});

test('a live capture collects chunks, reports its real level and stops cleanly', async () => {
  installFakeDom({});
  const session = await startMicCapture();
  const ctx = lastCtx as FakeAudioContext;
  assert.equal(session.sampleRate, 48000);
  fireAudio([0.5, -0.5]);
  assert.ok(session.level() > 0, 'the level must reflect the real captured input');
  fireAudio([0.25, 0.125]);
  const samples = await session.stop();
  assert.deepEqual(Array.from(samples), [0.5, -0.5, 0.25, 0.125]);
  // Cleanup invariants: everything is torn down on stop.
  assert.equal(ctx.processor.connectedTo, ctx.destination, 'the processor must reach a destination for its callback to fire');
  assert.equal(ctx.processor.disconnected, true);
  assert.equal(ctx.source.disconnected, true);
  assert.equal(ctx.closed, true);
  assert.ok(currentStream !== null);
  for (const track of currentStream.getTracks()) assert.equal(track.stopped, true);
});

test('stop() is idempotent: a second stop resolves with the same samples', async () => {
  installFakeDom({});
  const session = await startMicCapture();
  fireAudio([0.5, -0.5]);
  const first = await session.stop();
  const second = await session.stop();
  assert.deepEqual(Array.from(second), Array.from(first));
});

test('stop() rejects honestly when the capture never produced an audio buffer', async () => {
  installFakeDom({});
  const session = await startMicCapture();
  const ctx = lastCtx as FakeAudioContext;
  // No onaudioprocess callback ever fired (a suspended context or a dead
  // source): the capture is empty — an honest failure, never an empty wav
  // delivered as a silent "success".
  await assert.rejects(() => session.stop(), /no audio was captured/);
  assert.equal(ctx.closed, true);
  assert.ok(currentStream !== null);
  for (const track of currentStream.getTracks()) assert.equal(track.stopped, true);
});

test('stop() rejects honestly when the microphone delivered pure digital silence', async () => {
  installFakeDom({});
  const session = await startMicCapture();
  const ctx = lastCtx as FakeAudioContext;
  // A dead/denied fake source delivers exact zeros forever — never speech.
  // (This is the fake-media simulation failure: a valid silent wav was
  // delivered and the bridge answered ok with an empty transcript.)
  for (let i = 0; i < 3; i++) fireAudio(new Array(4096).fill(0));
  await assert.rejects(() => session.stop(), /no audio was captured/);
  assert.equal(ctx.closed, true);
  assert.ok(currentStream !== null);
  for (const track of currentStream.getTracks()) assert.equal(track.stopped, true);
});

test('a capture with at least one non-zero sample is never silenced by the guard', async () => {
  installFakeDom({});
  const session = await startMicCapture();
  // Mostly silence with one real sample: genuine capture, delivered as-is.
  fireAudio(new Array(4095).fill(0));
  fireAudio([0]);
  fireAudio([0.25]);
  const samples = await session.stop();
  assert.equal(samples.length, 4095 + 1 + 1);
  assert.equal(samples[4095 + 1], 0.25);
});