/**
 * Pure responsive framing layout (design/pip-mascot.md, "Responsive framing
 * and evolution layout").
 *
 * Pure module: NO three.js imports, NO DOM. The app camera looks at the world
 * origin from `(0, CAMERA.height, distance)`, so the projection depends on
 * the camera distance and the viewport aspect. `cameraDistanceFor` solves the
 * smallest distance (binary search) that keeps the whole resting form —
 * grown body, halo, crown, orbiting sparks, idle ticks, headband/ear housing,
 * mouth cavity and feet, with the breathing margin applied — inside the safe
 * frame inset (`FRAME_SAFE_NDC`) at any viewport (1280×800, 1024×768, the
 * 520×480 pet window and any narrower aspect). `framingSamplePoints` exposes
 * the exact sampled envelope; tests cover the aspect-ratio range and the
 * body-presence floor.
 *
 * Honesty: the fit is geometry over declared samples, not a rendered-pixel
 * proof. Transient juice bursts (ring/particles) are cosmetic feedback that
 * expands past the resting form and fades; they are not part of the resting
 * frame envelope.
 */

import { EVOLUTION, EVOLUTION_LAYOUT, PHYSICS } from './contract.ts';
import { EVOLUTION_STAGES, type EvolutionStage } from './evolution.ts';

/** The app camera: looks at the world origin from (0, height, distance). */
export const CAMERA = {
  /** Camera height (the camera aims at the origin, not straight ahead). */
  height: 0.35,
  /** Vertical field of view in degrees. */
  fovDegrees: 38,
  /** Floor distance for wide viewports. */
  minDistance: 4.6,
  /** Ceiling distance for very narrow viewports. */
  maxDistance: 14,
} as const;

/** Safe frame inset: every sampled form point stays within this |NDC|. */
export const FRAME_SAFE_NDC = 0.9;

/** The viewports the responsive fit is proven for. */
export const FIT_VIEWPORTS = {
  capture: { width: 1280, height: 800 },
  mid: { width: 1024, height: 768 },
  pet: { width: 520, height: 480 },
} as const;

/** A viewport's aspect (width / height), guarded. */
export function aspectOf(viewport: { width: number; height: number }): number {
  return viewport.width / Math.max(1, viewport.height);
}

const TAN_HALF_FOV = Math.tan((CAMERA.fovDegrees * Math.PI) / 360);

/**
 * Project a world point to normalized device coordinates for the app camera
 * (position (0, CAMERA.height, distance) looking at the origin). Pure.
 */
export function projectToNdc(
  point: readonly [number, number, number],
  distance: number,
  aspect: number,
): readonly [number, number] {
  const len = Math.hypot(CAMERA.height, distance);
  const fY = -CAMERA.height / len;
  const fZ = -distance / len;
  const upY = -fZ;
  const upZ = fY;
  const vY = point[1] - CAMERA.height;
  const vZ = point[2] - distance;
  const cy = vY * upY + vZ * upZ;
  const cz = vY * fY + vZ * fZ;
  return [point[0] / (cz * TAN_HALF_FOV * aspect), cy / (cz * TAN_HALF_FOV)];
}

/**
 * Deterministic root-local sample points of one evolution stage's form: the
 * body sphere plus its halo ring, crown band/points and orbiting sparks.
 */
export function evolutionSamplePoints(stage: EvolutionStage): Array<[number, number, number]> {
  const points: Array<[number, number, number]> = [];
  const L = EVOLUTION_LAYOUT;

  // Body sphere: latitude rings + poles.
  points.push([0, 1, 0], [0, -1, 0]);
  for (const cy of [-0.85, -0.5, 0, 0.5, 0.85]) {
    const ring = Math.sqrt(Math.max(0, 1 - cy * cy));
    for (let k = 0; k < 12; k++) {
      const phi = (k / 12) * 2 * Math.PI;
      points.push([Math.cos(phi) * ring, cy, Math.sin(phi) * ring]);
    }
  }

  if (stage.accessory === 'halo') {
    const radius = L.haloRadius + L.haloTube;
    for (const yOff of [-L.haloTube, L.haloTube]) {
      for (let k = 0; k < 24; k++) {
        const phi = (k / 24) * 2 * Math.PI;
        points.push([Math.cos(phi) * radius, L.haloY + yOff, Math.sin(phi) * radius]);
      }
    }
  }

  if (stage.accessory === 'crown') {
    const band = L.crownRadius + L.crownTube;
    for (const yOff of [-L.crownTube, L.crownTube]) {
      for (let k = 0; k < 24; k++) {
        const phi = (k / 24) * 2 * Math.PI;
        points.push([Math.cos(phi) * band, L.crownY + yOff, Math.sin(phi) * band]);
      }
    }
    const top = L.crownY + L.crownConeY + L.crownConeHeight / 2;
    const base = L.crownY + L.crownConeY - L.crownConeHeight / 2;
    for (let i = 0; i < 3; i++) {
      const angle = (i * 2 * Math.PI) / 3 + Math.PI / 6;
      const cx = Math.cos(angle) * L.crownRadius;
      const cz = Math.sin(angle) * L.crownRadius;
      points.push([cx, top, cz], [cx, base, cz]);
      points.push([
        Math.cos(angle) * (L.crownRadius + L.crownConeRadius),
        base,
        Math.sin(angle) * (L.crownRadius + L.crownConeRadius),
      ]);
    }
  }

  if (stage.orbiters) {
    const radius = L.orbiterRadius + L.orbiterSize;
    const yMax = L.orbiterBob + L.orbiterSize;
    for (const y of [-yMax, 0, yMax]) {
      for (let k = 0; k < 24; k++) {
        const phi = (k / 24) * 2 * Math.PI;
        points.push([Math.cos(phi) * radius, y, Math.sin(phi) * radius]);
      }
    }
  }

  return points;
}

/**
 * The maximal resting form envelope in root-local space: every evolution
 * stage's sampled form (body + halo + crown + orbiter sparks) plus the idle
 * energy ticks, headband/ear housing, mouth-cavity extents and the feet.
 */
export function framingLocalPoints(): Array<[number, number, number]> {
  const points: Array<[number, number, number]> = [];
  for (const stage of EVOLUTION_STAGES) points.push(...evolutionSamplePoints(stage));

  // Idle energy ticks (two box dashes off the upper-left of the head).
  points.push(
    [-1.18, 1.02 + 0.085, 0.25],
    [-1.18, 1.02 - 0.085, 0.25],
    [-1.18 - 0.0225, 1.02, 0.25],
    [-1.44, 0.7 + 0.065, 0.12],
    [-1.44, 0.7 - 0.065, 0.12],
    [-1.44 - 0.0175, 0.7, 0.12],
  );

  // Headband arc (radius 1.05 + tube 0.055) and ear cups / ear ring (x 1.13).
  for (const side of [-1, 1]) {
    points.push(
      [side * 1.13, 0.02, 0],
      [side * 1.13, 0.02 + 0.3, 0],
      [side * 1.13, 0.02 - 0.3, 0],
      [side * 1.13, 0.02, 0.3],
      [side * 1.13, 0.02, -0.3],
    );
  }
  for (let k = 0; k < 24; k++) {
    const a = (k / 24) * 2 * Math.PI + 0.12;
    points.push([Math.cos(a) * 1.105, Math.sin(a) * 1.105, 0.05]);
  }

  // Wide mouth cavity extents around mouthPos (0, -0.21, 1.01).
  for (const dx of [-0.34, 0.34]) {
    for (const dy of [-0.415, 0.415]) {
      for (const dz of [-0.153, 0.153]) {
        points.push([dx, -0.21 + dy, 1.01 + dz]);
      }
    }
  }

  // Feet (hemispheres at y -1.3, local extents).
  for (const side of [-1, 1]) {
    points.push(
      [side * 0.75, -1.3, 0.45],
      [side * 0.75, -1.3, -0.33],
      [side * 0.45, -1.3, 0.45],
      [side * 0.45, -1.3, -0.33],
    );
  }
  return points;
}

// The framing envelope applies the largest evolution scale plus the breathing
// margin (root scale grows to 1 + breathAmplitude, root lifts by the breath
// amplitude on top of the floor-preserving lift) — conservative, so breathing
// never pushes a sampled extreme out of the safe frame.
const MAX_STAGE = EVOLUTION_STAGES[EVOLUTION_STAGES.length - 1];
const FRAME_SCALE = MAX_STAGE.scale * (1 + PHYSICS.breathAmplitude);
const FRAME_LIFT = (MAX_STAGE.scale - 1) * EVOLUTION_LAYOUT.liftPerScale + PHYSICS.breathLiftAmplitude;

/** The maximal resting form envelope in world space for the camera solve. */
export function framingSamplePoints(): Array<[number, number, number]> {
  return framingLocalPoints().map((p) => [
    p[0] * FRAME_SCALE,
    p[1] * FRAME_SCALE + FRAME_LIFT,
    p[2] * FRAME_SCALE,
  ]);
}

const FRAMING_WORLD = framingSamplePoints();

/** Worst-case frame fit of a point set at one camera distance. */
export interface FrameFit {
  /** Largest |ndc x| over the sampled points. */
  maxAbsX: number;
  /** Largest |ndc y| over the sampled points. */
  maxAbsY: number;
  /** True when every point sits inside FRAME_SAFE_NDC. */
  fits: boolean;
}

/** Frame fit of the resting envelope at a camera distance and viewport. */
export function frameFitAt(
  distance: number,
  viewport: { width: number; height: number },
  points: ReadonlyArray<readonly [number, number, number]> = FRAMING_WORLD,
): FrameFit {
  const aspect = aspectOf(viewport);
  let maxAbsX = 0;
  let maxAbsY = 0;
  for (const point of points) {
    const [nx, ny] = projectToNdc(point, distance, aspect);
    maxAbsX = Math.max(maxAbsX, Math.abs(nx));
    maxAbsY = Math.max(maxAbsY, Math.abs(ny));
  }
  return { maxAbsX, maxAbsY, fits: maxAbsX <= FRAME_SAFE_NDC && maxAbsY <= FRAME_SAFE_NDC };
}

/**
 * The smallest camera distance at which the resting form fits inside the
 * safe frame inset for this viewport (binary search, deterministic). Pure.
 */
export function cameraDistanceFor(viewport: { width: number; height: number }): number {
  if (frameFitAt(CAMERA.minDistance, viewport).fits) return CAMERA.minDistance;
  if (!frameFitAt(CAMERA.maxDistance, viewport).fits) return CAMERA.maxDistance;
  let lo: number = CAMERA.minDistance;
  let hi: number = CAMERA.maxDistance;
  for (let i = 0; i < 40; i++) {
    const mid = (lo + hi) / 2;
    if (frameFitAt(mid, viewport).fits) hi = mid;
    else lo = mid;
  }
  return Math.ceil(hi * 1000) / 1000;
}

/**
 * The grown body's apparent height as a fraction of the viewport height
 * (0..1) at a camera distance — the "pleasing presence" metric. Pure.
 */
export function bodyPresenceAt(distance: number): number {
  const radius = MAX_STAGE.scale * (1 + PHYSICS.breathAmplitude);
  return radius / (distance * TAN_HALF_FOV);
}

/** The body presence at the viewport's solved camera distance. Pure. */
export function bodyPresence(viewport: { width: number; height: number }): number {
  return bodyPresenceAt(cameraDistanceFor(viewport));
}

/**
 * Desktop-pet mode (S1): the Electron shell renders the same solved form at
 * half its browser on-screen size. The lever is the camera — doubling the
 * distance halves the presence metric exactly (it scales as 1/distance) and
 * keeps the whole envelope inside the safe frame (the fit is monotone in
 * distance). The browser stage — no `data-desktop-pet` on <html> — keeps
 * `cameraDistanceFor` exactly as it is. Pure.
 */
export const PET_DISTANCE_FACTOR = 2;

/** The camera distance for desktop-pet mode: the browser solve, doubled. */
export function petCameraDistance(viewport: { width: number; height: number }): number {
  return cameraDistanceFor(viewport) * PET_DISTANCE_FACTOR;
}

/** The body presence in desktop-pet mode — exactly half the browser one. */
export function petBodyPresence(viewport: { width: number; height: number }): number {
  return bodyPresenceAt(petCameraDistance(viewport));
}

// Re-export the evolution scale tunable so tests can read the max stage size.
export { EVOLUTION };
