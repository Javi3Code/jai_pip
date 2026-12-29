/**
 * Durable verification probe (design/pip-mascot.md, "Responsive framing and
 * evolution layout", "Mouth layer coherence").
 *
 * Independent, regression-pinning checks for the pure modules:
 * - the framing projection matches an independent view-matrix derivation;
 * - the solved camera distances, NDC bounds and body presence are the
 *   measured values, the solve is minimal, and the old fixed D=4.6 fails;
 * - the framing envelope covers crown, orbiting sparks, ticks, housing,
 *   mouth cavity and feet with the breathing margin applied;
 * - speech window edges are closed under reduced motion, listening level math
 *   is bounded and the mouth smile/cavity layers are mutually exclusive.
 *
 * This is a probe, not a unit mirror: it derives its expectations
 * independently (own vector/matrix math, measured numbers, boundary
 * semantics) so a silent regression in the modules fails here.
 */
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { EVOLUTION, EVOLUTION_LAYOUT, PHYSICS } from './contract.ts';
import {
  CAMERA,
  FIT_VIEWPORTS,
  FRAME_SAFE_NDC,
  bodyPresence,
  cameraDistanceFor,
  frameFitAt,
  framingLocalPoints,
  framingSamplePoints,
  petBodyPresence,
  petCameraDistance,
  projectToNdc,
} from './layout.ts';
import { SPEECH, previewSpeechOpen, speakAt } from './speak.ts';
import {
  LISTEN,
  ZERO_LISTENING_REACTION,
  bufferRms,
  listeningReaction,
  stepLevel,
} from './listen.ts';
import { MOUTH_CAVITY_SCALE, mouthLayers } from './expression.ts';

type Vec3 = readonly [number, number, number];

const sub = (a: Vec3, b: Vec3): Vec3 => [a[0] - b[0], a[1] - b[1], a[2] - b[2]];
const dot = (a: Vec3, b: Vec3): number => a[0] * b[0] + a[1] * b[1] + a[2] * b[2];
const cross = (a: Vec3, b: Vec3): Vec3 => [
  a[1] * b[2] - a[2] * b[1],
  a[2] * b[0] - a[0] * b[2],
  a[0] * b[1] - a[1] * b[0],
];
const norm = (a: Vec3): Vec3 => {
  const l = Math.hypot(a[0], a[1], a[2]);
  return [a[0] / l, a[1] / l, a[2] / l];
};

/** Independent look-at-origin view projection (no layout.ts math reused). */
function viewMatrixProject(
  point: Vec3,
  distance: number,
  viewport: { width: number; height: number },
): readonly [number, number] {
  const eye: Vec3 = [0, CAMERA.height, distance];
  const target: Vec3 = [0, 0, 0];
  const up: Vec3 = [0, 1, 0];
  const forward = norm(sub(target, eye));
  const right = norm(cross(forward, up));
  const camUp = cross(right, forward);
  const v = sub(point, eye);
  const cx = dot(v, right);
  const cy = dot(v, camUp);
  const cz = dot(v, forward);
  const tanHalf = Math.tan((CAMERA.fovDegrees * Math.PI) / 360);
  const aspect = viewport.width / viewport.height;
  return [cx / (cz * tanHalf * aspect), cy / (cz * tanHalf)];
}

test('probe: projection equals an independent view-matrix derivation', () => {
  const probes: Vec3[] = [
    [0, 0, 0],
    [1, -0.5, 1.2],
    [-1.6, 0.8, -0.4],
    [0, 1.7, 0.3],
    ...framingSamplePoints().filter((_, i) => i % 71 === 0),
  ];
  for (const viewport of [FIT_VIEWPORTS.capture, FIT_VIEWPORTS.mid, FIT_VIEWPORTS.pet]) {
    const aspect = viewport.width / viewport.height;
    for (const distance of [4.6, 5.869, 11.3]) {
      for (const point of probes) {
        const a = projectToNdc(point, distance, aspect);
        const b = viewMatrixProject(point, distance, viewport);
        assert.ok(
          Math.abs(a[0] - b[0]) < 1e-9 && Math.abs(a[1] - b[1]) < 1e-9,
          `projection mismatch at ${distance} ${viewport.width}x${viewport.height} point ${point}`,
        );
      }
    }
  }
});

test('probe: solved framing numbers and body presence at the required viewports', () => {
  const EXPECTED = [
    { name: 'capture', vp: FIT_VIEWPORTS.capture, x: 0.552, y: 0.9 },
    { name: 'mid', vp: FIT_VIEWPORTS.mid, x: 0.662, y: 0.9 },
    { name: 'pet', vp: FIT_VIEWPORTS.pet, x: 0.815, y: 0.9 },
  ] as const;
  for (const e of EXPECTED) {
    const distance = cameraDistanceFor(e.vp);
    assert.equal(distance, 5.869, `${e.name} solved distance`);
    const fit = frameFitAt(distance, e.vp);
    assert.equal(fit.fits, true);
    assert.ok(Math.abs(fit.maxAbsX - e.x) < 1e-3, `${e.name} x=${fit.maxAbsX}`);
    assert.ok(Math.abs(fit.maxAbsY - e.y) < 1e-3, `${e.name} y=${fit.maxAbsY}`);
    assert.ok(fit.maxAbsX <= FRAME_SAFE_NDC && fit.maxAbsY <= FRAME_SAFE_NDC);
    assert.ok(Math.abs(bodyPresence(e.vp) - 0.585) < 1e-3, `${e.name} presence`);
    assert.ok(bodyPresence(e.vp) >= 0.5, 'ball keeps a pleasing presence');
  }
  // Narrow aspect lengthens the camera; 400×800 (aspect 0.5) solves to 11.3.
  const narrow = { width: 400, height: 800 };
  assert.equal(cameraDistanceFor(narrow), 11.3);
  assert.equal(frameFitAt(11.3, narrow).fits, true);
  assert.ok(Math.abs(bodyPresence(narrow) - 0.304) < 1e-3);
});

test('probe: the desktop-pet solve is the browser solve doubled — independently derived', () => {
  // Independent derivation (the module's pet helpers are the claim under
  // test): the on-screen size metric scales as 1/distance through the same
  // tanHalfFov derived above, so doubling the camera distance halves it;
  // the safe-frame fit is monotone in distance, so the doubled distance
  // still fits everything the browser solve fits.
  const tanHalf = Math.tan((CAMERA.fovDegrees * Math.PI) / 360);
  const maxScale = EVOLUTION.scales[EVOLUTION.scales.length - 1];
  const radius = maxScale * (1 + PHYSICS.breathAmplitude);
  for (const vp of [FIT_VIEWPORTS.capture, FIT_VIEWPORTS.mid, FIT_VIEWPORTS.pet]) {
    const browser = cameraDistanceFor(vp);
    const pet = petCameraDistance(vp);
    assert.equal(pet, browser * 2, `${vp.width}x${vp.height} doubled distance`);
    assert.ok(
      Math.abs(radius / (pet * tanHalf) - bodyPresence(vp) / 2) < 1e-9,
      'presence halves with the doubled distance',
    );
    assert.ok(Math.abs(bodyPresence(vp) - 0.585) < 1e-3, 'browser presence unchanged');
    assert.ok(
      Math.abs(petBodyPresence(vp) - radius / (browser * 2 * tanHalf)) < 1e-12,
      'pet presence matches the independent derivation',
    );
    assert.equal(frameFitAt(pet, vp).fits, true, 'the pet solve fits the envelope');
    assert.equal(frameFitAt(browser, vp).fits, true, 'the browser solve fits');
  }
  // S1 keeps the pet window at 520x480: only the camera moved, not the frame.
  assert.deepEqual(FIT_VIEWPORTS.pet, { width: 520, height: 480 });
});

test('probe: solve is minimal and the old fixed D=4.6 fails (clipped)', () => {
  const viewport = FIT_VIEWPORTS.capture;
  const d = cameraDistanceFor(viewport);
  assert.equal(frameFitAt(d, viewport).fits, true);
  assert.equal(frameFitAt(d - 0.1, viewport).fits, false, 'closer camera breaks the fit');
  assert.equal(frameFitAt(CAMERA.minDistance, viewport).fits, false, 'min distance is not enough');
  assert.equal(frameFitAt(CAMERA.maxDistance, viewport).fits, true);
  // The pre-fix fixed distance would have projected past the frame edge.
  const old = frameFitAt(4.6, viewport);
  assert.equal(old.fits, false);
  assert.ok(old.maxAbsY > 1 && Math.abs(old.maxAbsY - 1.181) < 1e-3, `old y=${old.maxAbsY}`);
});

test('probe: framing envelope covers all parts with the breathing margin', () => {
  const local = framingLocalPoints();
  const world = framingSamplePoints();
  assert.equal(local.length, world.length);
  assert.ok(local.length >= 600, `envelope has ${local.length} samples`);

  const maxScale = EVOLUTION.scales[EVOLUTION.scales.length - 1];
  assert.equal(maxScale, 1.16);
  const effScale = maxScale * (1 + PHYSICS.breathAmplitude);
  const effLift =
    (maxScale - 1) * EVOLUTION_LAYOUT.liftPerScale + PHYSICS.breathLiftAmplitude;
  assert.ok(Math.abs(effScale - 1.1832) < 1e-9);
  assert.ok(Math.abs(effLift - 0.238) < 1e-9);
  assert.ok(effScale > maxScale, 'breathing margin scales the envelope');
  assert.ok(
    effLift > (maxScale - 1) * EVOLUTION_LAYOUT.liftPerScale,
    'breathing margin lifts the envelope',
  );
  for (let i = 0; i < world.length; i += 37) {
    const w = world[i];
    const p = local[i];
    assert.ok(Math.abs(w[0] - p[0] * effScale) < 1e-12);
    assert.ok(Math.abs(w[1] - (p[1] * effScale + effLift)) < 1e-12);
    assert.ok(Math.abs(w[2] - p[2] * effScale) < 1e-12);
  }

  const xs = local.map((p) => p[0]);
  const ys = local.map((p) => p[1]);
  const zs = local.map((p) => p[2]);
  const crownTop =
    EVOLUTION_LAYOUT.crownY +
    EVOLUTION_LAYOUT.crownConeY +
    EVOLUTION_LAYOUT.crownConeHeight / 2;
  assert.ok(Math.max(...ys) >= crownTop, 'crown points are sampled');
  assert.ok(Math.min(...ys) <= -1.3, 'feet ground contact is sampled');
  assert.ok(Math.min(...xs) <= -1.44, 'idle energy ticks are sampled');
  assert.ok(Math.max(...xs) >= 1.13, 'ear housing is sampled');
  assert.ok(Math.max(...zs) >= 1.01 + 0.153, 'mouth cavity front is sampled');
  const orbiterRadius = EVOLUTION_LAYOUT.orbiterRadius + EVOLUTION_LAYOUT.orbiterSize;
  const hasOrbiter = local.some(
    (p) =>
      Math.abs(Math.hypot(p[0], p[2]) - orbiterRadius) < 1e-6 &&
      Math.abs(p[1]) <= EVOLUTION_LAYOUT.orbiterBob + EVOLUTION_LAYOUT.orbiterSize + 1e-9,
  );
  assert.equal(hasOrbiter, true, 'orbiting sparks are sampled');
});

test('probe: speech window edges are closed even under reduced motion', () => {
  const START = 1000;
  const DURATION = 2000;
  const drive = { durationMs: DURATION, startedAtMs: START };
  for (const reduced of [false, true]) {
    for (const now of [START - 5000, START - 1, START, START + DURATION, START + DURATION + 1]) {
      assert.equal(
        speakAt(drive, now, reduced).open,
        0,
        `outside window must be closed (reduced=${reduced}, now=${now})`,
      );
    }
    assert.equal(speakAt({ durationMs: 0, startedAtMs: START }, START + 50, reduced).open, 0);
  }
  assert.equal(speakAt(drive, START + 1000, true).open, SPEECH.reducedOpen);
  assert.ok(speakAt(drive, START + 250, false).open > 0);

  const preview = { durationMs: 0, startedAtMs: 0, preview: true };
  const period = SPEECH.previewWindowMs + SPEECH.previewRestMs;
  for (const reduced of [false, true]) {
    for (const now of [SPEECH.previewWindowMs + 1, period - 1, period + SPEECH.previewWindowMs]) {
      assert.equal(speakAt(preview, now, reduced).open, 0, `preview rest gap at ${now}`);
    }
  }
  assert.equal(speakAt(preview, 500, true).open, SPEECH.reducedOpen);
  assert.equal(speakAt(preview, Number.NaN, true).open, 0);
  // Preview envelope stays bounded and cyclic; starts and ends closed.
  assert.equal(previewSpeechOpen(0), 0);
  assert.equal(previewSpeechOpen(SPEECH.previewWindowMs), 0);
  assert.equal(previewSpeechOpen(777), previewSpeechOpen(777 + period));
  for (let t = 0; t <= period; t += 25) {
    const v = previewSpeechOpen(t);
    assert.ok(v >= 0 && v <= 1, `preview open ${v} at ${t}`);
  }
});

test('probe: listening level math is bounded and reaction is proportional', () => {
  assert.equal(bufferRms([]), 0);
  assert.equal(bufferRms([0, 0, 0]), 0);
  assert.ok(Math.abs(bufferRms([0.5, -0.5]) - 0.5) < 1e-12);
  assert.equal(bufferRms([Number.NaN, Number.POSITIVE_INFINITY]), 0);

  const dt = 1 / 60;
  assert.ok(stepLevel(0, 1, dt) > 1 - stepLevel(1, 0, dt), 'attack is faster than release');
  assert.equal(stepLevel(0.4, 1, 0), 0.4);
  assert.equal(stepLevel(0.4, 1, -1), 0.4);
  assert.ok(stepLevel(0, 2, dt) <= 1 && stepLevel(-2, 1, dt) >= 0);
  assert.ok(LISTEN.fullScaleRms > 0 && LISTEN.attackRate > LISTEN.releaseRate);

  assert.deepEqual(listeningReaction(0), ZERO_LISTENING_REACTION);
  assert.deepEqual(listeningReaction(Number.NaN), ZERO_LISTENING_REACTION);
  const full = listeningReaction(1);
  assert.equal(full.micBoost, LISTEN.micBoost);
  assert.equal(full.glow, LISTEN.glow);
  assert.equal(full.eyeWiden, LISTEN.eyeWiden);
  assert.equal(full.mouthOpen, LISTEN.mouthOpen);
  assert.deepEqual(listeningReaction(2), full, 'clamped at full level');
  assert.ok(Math.abs(listeningReaction(0.5).mouthOpen - full.mouthOpen / 2) < 1e-12);
  for (const v of [full.micBoost, full.glow, full.eyeWiden, full.mouthOpen]) {
    assert.ok(v > 0 && v < 2, 'subtle positive additive reaction');
  }
});

test('probe: mouth boundary — smile and cavity are mutually exclusive', () => {
  assert.equal(MOUTH_CAVITY_SCALE, 1.4);
  assert.deepEqual(mouthLayers(1), { cavity: false, smile: true });
  assert.deepEqual(mouthLayers(MOUTH_CAVITY_SCALE), { cavity: false, smile: true });
  assert.deepEqual(mouthLayers(MOUTH_CAVITY_SCALE + 1e-9), { cavity: true, smile: false });
  assert.deepEqual(mouthLayers(2.6), { cavity: true, smile: false });
  assert.deepEqual(mouthLayers(Number.NaN), { cavity: false, smile: true });
  assert.deepEqual(mouthLayers(Number.POSITIVE_INFINITY), { cavity: false, smile: true });
  assert.deepEqual(mouthLayers(-1), { cavity: false, smile: true });
  for (let scale = 0.5; scale <= 3.5; scale += 0.05) {
    const layers = mouthLayers(scale);
    assert.equal(layers.cavity && layers.smile, false, `both layers at ${scale}`);
    assert.equal(layers.cavity, scale > MOUTH_CAVITY_SCALE, `cavity rule at ${scale.toFixed(2)}`);
    assert.equal(layers.smile, !layers.cavity, `smile rule at ${scale.toFixed(2)}`);
  }
});
