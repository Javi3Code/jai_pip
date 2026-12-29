// Unit tests for the pure responsive framing layout (./layout.ts): the
// camera distance solves the whole resting form (body, halo, crown, orbiting
// sparks, ticks, housing, mouth cavity, feet + breathing margin) inside the
// safe frame inset across the aspect-ratio range, with a body-presence floor.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { EVOLUTION_LAYOUT } from './contract.ts';
import {
  CAMERA,
  FIT_VIEWPORTS,
  FRAME_SAFE_NDC,
  PET_DISTANCE_FACTOR,
  aspectOf,
  bodyPresence,
  cameraDistanceFor,
  evolutionSamplePoints,
  frameFitAt,
  framingLocalPoints,
  framingSamplePoints,
  petBodyPresence,
  petCameraDistance,
  projectToNdc,
} from './layout.ts';
import { EVOLUTION_STAGES } from './evolution.ts';

test('the camera projects the origin to the view centre (lookAt origin)', () => {
  const [ox, oy] = projectToNdc([0, 0, 0], 5, 1.6);
  assert.ok(Math.abs(ox) < 1e-12 && Math.abs(oy) < 1e-12, `origin ${ox},${oy}`);
  const [x, y] = projectToNdc([1, 0, 0], 5, 1.6);
  assert.ok(x > 0 && Math.abs(y) < 1e-12, 'right of origin projects right');
});

test('sample coverage includes body plus crown, orbiters, ticks, housing, feet', () => {
  const local = framingLocalPoints();
  assert.ok(local.length > 250, 'envelope samples every part');
  const maxY = Math.max(...local.map((p) => p[1]));
  const minY = Math.min(...local.map((p) => p[1]));
  const minX = Math.min(...local.map((p) => p[0]));
  const maxX = Math.max(...local.map((p) => p[0]));
  assert.ok(maxY >= EVOLUTION_LAYOUT.crownY, 'crown rises above the body');
  assert.ok(minY <= -1.3, 'feet ground contact is sampled');
  assert.ok(minX <= -1.44, 'idle energy ticks are sampled');
  assert.ok(maxX >= 1.13, 'ear housing is sampled');
  const zenith = EVOLUTION_STAGES.at(-1)!;
  const orbit = evolutionSamplePoints(zenith).some((p) => Math.abs(p[0]) > 1.1);
  assert.equal(orbit, true, 'orbiting sparks are sampled');

  // The old fixed camera distance clipped the form — the regression is real.
  const old = frameFitAt(4.6, FIT_VIEWPORTS.capture);
  assert.equal(old.fits, false, `D=4.6 must fail, y=${old.maxAbsY}`);
});

test('required viewports fit inside the safe inset with a pleasing presence', () => {
  for (const viewport of Object.values(FIT_VIEWPORTS)) {
    const d = cameraDistanceFor(viewport);
    const fit = frameFitAt(d, viewport);
    assert.equal(
      fit.fits,
      true,
      `${viewport.width}x${viewport.height} D=${d}: x=${fit.maxAbsX.toFixed(3)} y=${fit.maxAbsY.toFixed(3)}`,
    );
    assert.ok(fit.maxAbsX <= FRAME_SAFE_NDC && fit.maxAbsY <= FRAME_SAFE_NDC);
    assert.ok(d > CAMERA.minDistance && d <= CAMERA.maxDistance);
    const presence = bodyPresence(viewport);
    assert.ok(presence >= 0.5, `ball presence ${presence.toFixed(3)} should stay pleasing`);
    assert.ok(presence <= 0.75, 'ball stays comfortably inside the frame');
  }
  assert.deepEqual(FIT_VIEWPORTS.capture, { width: 1280, height: 800 });
  assert.deepEqual(FIT_VIEWPORTS.mid, { width: 1024, height: 768 });
  assert.deepEqual(FIT_VIEWPORTS.pet, { width: 520, height: 480 });
});

test('the aspect-ratio range fits with a presence floor and a monotone solve', () => {
  let previousDistance = 0;
  for (let aspect = 0.5; aspect <= 2.5001; aspect += 0.1) {
    const viewport = { width: Math.round(aspect * 800), height: 800 };
    const d = cameraDistanceFor(viewport);
    const fit = frameFitAt(d, viewport);
    assert.equal(
      fit.fits,
      true,
      `aspect ${aspect.toFixed(2)} D=${d}: x=${fit.maxAbsX.toFixed(3)} y=${fit.maxAbsY.toFixed(3)}`,
    );
    assert.ok(bodyPresence(viewport) >= 0.28, `presence floor at aspect ${aspect.toFixed(2)}`);
    assert.ok(d >= CAMERA.minDistance && d <= CAMERA.maxDistance);
    if (aspect > 1.0) {
      // Vertical framing bounds the solve for landscape aspects: the distance
      // stops shrinking once the aspect is tall enough.
      assert.ok(d <= previousDistance + 1e-6, `distance grows as the aspect narrows (${aspect.toFixed(2)})`);
    }
    previousDistance = d;
  }
  assert.ok(
    cameraDistanceFor(FIT_VIEWPORTS.pet) > cameraDistanceFor(FIT_VIEWPORTS.capture) ||
      cameraDistanceFor(FIT_VIEWPORTS.pet) === cameraDistanceFor(FIT_VIEWPORTS.capture),
    '560x480 is solved by the same vertical bound',
  );
  const narrow = cameraDistanceFor({ width: 400, height: 800 });
  assert.ok(narrow > cameraDistanceFor(FIT_VIEWPORTS.capture), 'narrow aspect needs a longer camera');
});

test('the solved distance is minimal and the fit check is never vacuous', () => {
  const viewport = FIT_VIEWPORTS.capture;
  const d = cameraDistanceFor(viewport);
  assert.equal(frameFitAt(d, viewport).fits, true);
  assert.equal(frameFitAt(d - 0.1, viewport).fits, false, 'a closer camera breaks the fit');
  assert.equal(frameFitAt(5, viewport, [[0, 3, 0]]).fits, false, 'an oversize point fails');
  assert.equal(aspectOf(viewport), 1.6);
  assert.ok(framingSamplePoints().length === framingLocalPoints().length);
});

test('desktop-pet mode halves the on-screen size; the browser solve is untouched', () => {
  for (const viewport of Object.values(FIT_VIEWPORTS)) {
    const browser = cameraDistanceFor(viewport);
    const pet = petCameraDistance(viewport);
    assert.equal(
      pet,
      browser * PET_DISTANCE_FACTOR,
      `${viewport.width}x${viewport.height} pet distance is the browser solve doubled`,
    );
    // S1: the browser stage keeps its exact framing — the same solved
    // distance and fit as before the pet gate existed.
    assert.equal(browser, 5.869, `${viewport.width}x${viewport.height} browser distance unchanged`);
    assert.equal(frameFitAt(browser, viewport).fits, true);
    // The pet solve keeps the whole envelope inside the safe frame too: the
    // fit is monotone in distance, so a longer camera only adds margin.
    assert.equal(frameFitAt(pet, viewport).fits, true);
    // Presence — the deterministic on-screen size metric — halves exactly.
    assert.ok(
      Math.abs(petBodyPresence(viewport) - bodyPresence(viewport) / 2) < 1e-12,
      'pet presence is exactly half the browser presence',
    );
    assert.ok(Math.abs(petBodyPresence(viewport) - 0.2926) < 1e-3, 'pet presence pinned');
    assert.ok(petBodyPresence(viewport) < bodyPresence(viewport), 'the pet renders smaller');
  }
});
