import { useEffect, useMemo, useRef } from 'react';
import * as THREE from 'three';
import { useFrame, useThree, type ThreeEvent } from '@react-three/fiber';

import { PALETTE, PHYSICS, PROPORTIONS, JUICE, EVOLUTION_LAYOUT, MATERIALS, ZAMPA } from './contract.ts';
import { createEatState, eatPose, startEating, stepEat } from './eat.ts';
import type { ZampaPose } from './zampa.ts';
import {
  createExpressionState,
  expressionForMood,
  mouthColorFor,
  mouthLayers,
  MOUTH_CAVITY_SCALE,
  stepExpression,
  type MoodExpression,
} from './expression.ts';
import {
  createGazeState,
  stepGaze,
  type GazePointer,
  type GazeState,
} from './gaze.ts';
import { EVOLUTION_STAGES, type EvolutionStage } from './evolution.ts';
import { type Skin } from './skins.ts';
import {
  createJuiceState,
  juicePose,
  stepJuice,
  triggerJuice,
  type JuiceKind,
  type JuiceState,
} from './juice.ts';
import { createPhysicsState, stepPhysics, type PhysicsState } from './physics.ts';
import { pointerNdc } from './pointer.ts';
import { poseForState, type MascotState } from './state.ts';
import { speakAt, type SpeechDrive } from './speak.ts';
import {
  ZERO_LISTENING_REACTION,
  listeningReaction,
  previewListeningLevel,
  stepLevel,
} from './listen.ts';
import type { Mood } from '../progression/mood.ts';

export type { SpeechDrive };

/**
 * The PIP rest pose, built mesh-by-mesh from the contract's part inventory
 * (design/pip-mascot.md, "Visual contract"). Every part below maps 1:1 to a
 * PART_IDS entry in ./contract.ts.
 */

const R = PROPORTIONS.bodyRadius;
const FLOOR_Y = -1.3;

/** Point on a sphere: theta = polar angle from +Y, phi = azimuth (PI/2 = front +Z). */
function onSphere(
  r: number,
  theta: number,
  phi: number,
): [number, number, number] {
  return [
    -r * Math.cos(phi) * Math.sin(theta),
    r * Math.cos(theta),
    r * Math.sin(phi) * Math.sin(theta),
  ];
}

// Sample the entire face, not just its rounded boundary. Bending only the
// perimeter leaves long, flat triangle chords buried inside the body.
function curvedPlateGeometry(
  w: number, h: number, r: number, cy: number, radius: number,
): THREE.PlaneGeometry {
  const geo = new THREE.PlaneGeometry(1, 1, 48, 32);
  const pos = geo.getAttribute('position');
  for (let i = 0; i < pos.count; i++) {
    const dy = pos.getY(i) * h;
    const inset = Math.max(0, Math.abs(dy) - (h / 2 - r));
    const half = w / 2 - r + Math.sqrt(Math.max(0, r * r - inset * inset));
    const x = pos.getX(i) * 2 * half;
    const y = cy + dy;
    pos.setXYZ(i, x, y, Math.sqrt(radius * radius - x * x - y * y));
  }
  geo.computeVertexNormals();
  return geo;
}

// Visor: wide rounded rectangle, corner radius 40% of its height (contract).
const VISOR_W = 1.3;
const VISOR_H = 0.62;
const VISOR_CY = 0.22;
const VISOR_R = VISOR_H * PROPORTIONS.visorCornerRadiusRatio;

// Eyes: vertical pills, height:width = contract eyeAspect, no pupils.
const EYE_THETA = 1.32;
const EYE_PHI_OFFSET = 0.3;
const EYE_RADIUS = 0.085;
const EYE_LENGTH = EYE_RADIUS * 2 * (PROPORTIONS.eyeAspect - 1);
const EYE_SHELL = 1.075;

// Juice particles (C4): deterministic Fibonacci-sphere directions so the
// burst reads as a spark shell, never a random clump. Pure data — the burst
// machine in ./juice.ts drives the spread and the fade.
const PARTICLE_DIRS: ReadonlyArray<readonly [number, number, number]> = Array.from(
  { length: JUICE.particleCount },
  (_, i) => {
    const y = 1 - (2 * (i + 0.5)) / JUICE.particleCount;
    const radius = Math.sqrt(Math.max(0, 1 - y * y));
    const theta = i * 2.399963229728653; // golden angle
    return [Math.cos(theta) * radius, y, Math.sin(theta) * radius];
  },
);

// Orbiting sparks (C3, surge/zenith stages): a slow orbit around the body,
// restrained by the shared EVOLUTION_LAYOUT tunables (./layout.ts).

// Eat-the-prompt orb: the glowing prompt blob flies in from the prompt
// panel's side of the screen into the mouth. The side/bottom choice matches
// the .prompt-panel media query in index.css (beside the ball on wide
// windows, below it on narrow ones — the desktop-pet window).
const PANEL_SIDE_BREAKPOINT = 860;
const ORB_FROM_SIDE: [number, number, number] = [1.7, 0.35, 0.7];
const ORB_FROM_BOTTOM: [number, number, number] = [0, -1.6, 0.8];

/** Point along the orb path: eased from the panel side into the mouth. */
function orbPoint(
  from: [number, number, number],
  to: [number, number, number],
  t: number,
): [number, number, number] {
  const e = t * t; // ease-in: the orb accelerates into the mouth
  return [
    from[0] + (to[0] - from[0]) * e,
    from[1] + (to[1] - from[1]) * e,
    from[2] + (to[2] - from[2]) * e,
  ];
}

const glowMaterialProps = {
  emissiveIntensity: 2.4,
  toneMapped: false,
} as const;

/** Read the reduced-motion preference synchronously; false without a DOM. */
function prefersReducedMotion(): boolean {
  return (
    typeof window !== 'undefined' &&
    typeof window.matchMedia === 'function' &&
    window.matchMedia('(prefers-reduced-motion: reduce)').matches
  );
}

export interface MascotProps {
  /**
   * Called when an eye pill is pressed (a click, not a drag) — the prompt
   * shell opens/closes. Optional so the rest pose keeps working without it.
   */
  onEyePress?: () => void;
  /**
   * When true the prompt panel is open: the mouth opens wide as the
   * prompt-open reaction and the eyes widen with excited anticipation.
   */
  mouthOpen?: boolean;
  /**
   * When true the mascot is in the `error` state: the cyan
   * accents shift to warning amber and a warning glyph appears in the visor.
   * Recovery is an interaction with the mascot (visor press / pill press),
   * not a control on the error state itself.
   */
  error?: boolean;
  /**
   * Drives the `speaking` state: while present the mouth
   * animates open/closed with the speech rhythm (a deterministic oscillation
   * driven by the audio duration, not a baked constant) and the eyes relax.
   * Additive like `error` — the rest pose and physics are untouched.
   */
  speech?: SpeechDrive | null;
  /**
   * Incremented to trigger the eat-the-prompt animation (spec S3): the
   * ball eats the prompt it just sent. Cosmetic feedback only — the send
   * flow and its honest result are untouched by it.
   */
  eatToken?: number;
  /**
   * The current mood (C2 presentation): drives the face — eye width/height,
   * mouth curve (smile/flat/frown), mouth openness and accent glow. The
   * expression eases toward the mood target every frame (./expression.ts).
   */
  mood?: Mood;
  /**
   * The evolution stage for the current level (C3): drives the form — body
   * scale, accent glow and the accessory (halo / crown / orbiters). The
   * scale eases toward the stage, so an evolution reads as a change, not a
   * snap (./evolution.ts).
   */
  evolution?: EvolutionStage;
  /**
   * The active skin (D3): a palette/accent variant ORTHOGONAL to the
   * evolution form — the composition is evolution form x skin palette, a
   * skin never replaces the form. Feeds the accent material and the
   * body/visor/mouth colours; omitted or null keeps the contract palette.
   */
  skin?: Skin | null;
  /**
   * Incremented to trigger a juice burst (C4): the kind plus a token, the
   * same pattern as `eatToken`. Cosmetic feedback only — glow, ring and
   * particles; the reduced-motion path keeps the glow pulse and drops the
   * motion (./juice.ts).
   */
  juice?: { kind: JuiceKind; token: number } | null;
  /**
   * The named contract state (design/pip-mascot.md, state table): idle,
   * focused, prompt-open, listening, speaking, error. It drives the visible
   * pose through the pure table in ./state.ts. Optional: when omitted it is
   * derived from the legacy `error` / `speech` / `mouthOpen` props.
   */
  state?: MascotState;
  /**
   * Deterministic reduced-motion override for automated visual validation
   * (`?pip-reduced-motion=1`). Undefined follows the media query.
   */
  reducedMotion?: boolean;
  /**
   * Called when the body is tapped — a press that barely moved and did not
   * start on an eye. The care interaction (petting): love mood + bond.
   */
  onPetPress?: () => void;
  /**
   * Real STT capture level getter, 0..1, sampled every frame while listening
   * (the mic adapter derives it from the input RMS — never a fake meter).
   * Absent or null: no level reaction (the listening base pose holds).
   */
  listenLevel?: (() => number) | null;
  /**
   * Documented preview-only listening pulse (`?pip-state=listening`): a
   * deterministic periodic level so a capture shows the state alive. Off by
   * default; flagged by `data-pip-preview="1"` on the stage root.
   */
  listenPreview?: boolean;
  /**
   * The "zampa" eating-effect pose ref (S2): while active the mouth opens
   * exaggeratedly wide (wider than the plain eat mouth) and the eyes widen
   * with the effort. Read per frame from the ref so the 60fps pose never
   * re-renders the canvas. Cosmetic only — null keeps the rest pose.
   */
  zampaRef?: { current: ZampaPose | null } | null;
}

export function Mascot({
  onEyePress,
  mouthOpen = false,
  error = false,
  speech = null,
  eatToken = 0,
  mood = 'neutral',
  evolution = EVOLUTION_STAGES[0],
  skin = null,
  juice = null,
  state,
  reducedMotion,
  onPetPress,
  listenLevel = null,
  listenPreview = false,
  zampaRef = null,
}: MascotProps = {}) {
  // The named contract state: the explicit `state` prop wins; without it the
  // legacy props derive one (backwards compatible rest pose).
  const resolvedState: MascotState =
    state ?? (error ? 'error' : speech ? 'speaking' : mouthOpen ? 'prompt-open' : 'idle');
  const pose = poseForState(resolvedState);
  const warn = pose.warn;
  // The shared accent colour for this state + skin: cyan/skin accent at rest,
  // warning amber in `error` (the mouth, ring and particles share it too).
  const accentColor = warn ? PALETTE.warningAmber : (skin?.palette.accent ?? PALETTE.cyanGlow);
  const visorGeo = useMemo(
    () => curvedPlateGeometry(VISOR_W, VISOR_H, VISOR_R, VISOR_CY, 1.05),
    [],
  );
  const visorRimGeo = useMemo(
    () =>
      curvedPlateGeometry(
        VISOR_W + 0.1,
        VISOR_H + 0.12,
        VISOR_R + 0.04,
        VISOR_CY,
        1.035,
      ),
    [],
  );
  const micGeo = useMemo(() => {
    const curve = new THREE.CatmullRomCurve3([
      new THREE.Vector3(1.04, -0.1, 0.1),
      new THREE.Vector3(1.0, -0.42, 0.36),
      new THREE.Vector3(0.8, -0.6, 0.6),
      new THREE.Vector3(0.54, -0.64, 0.78),
    ]);
    return new THREE.TubeGeometry(curve, 40, 0.028, 10, false);
  }, []);
  const micEndQuat = useMemo(() => {
    const tangent = new THREE.Vector3(-0.81, -0.14, 0.56).normalize();
    return new THREE.Quaternion().setFromUnitVectors(
      new THREE.Vector3(0, 1, 0),
      tangent,
    );
  }, []);

  const eyeLeftPos = onSphere(EYE_SHELL, EYE_THETA, Math.PI / 2 - EYE_PHI_OFFSET);
  const eyeRightPos = onSphere(EYE_SHELL, EYE_THETA, Math.PI / 2 + EYE_PHI_OFFSET);
  const mouthPos = onSphere(1.03, 1.78, Math.PI / 2);

  // --- Physics wiring: the pure simulation in ./physics.ts is
  // stepped every frame and its state applied to the scene here. ---
  const simRef = useRef<PhysicsState>(
    createPhysicsState((Math.random() * 0x7fffffff) | 0),
  );
  const pendingDragRef = useRef({ dx: 0, dy: 0 });
  const dragRef = useRef({ active: false, x: 0, y: 0 });
  const rootRef = useRef<THREE.Group>(null);
  const camera = useThree((s) => s.camera);
  // The canvas element: the pet window docks the mascot by translating it
  // (App.tsx), so pointer coordinates are mapped through the canvas's own
  // bounding rect, never the window viewport (`./pointer.ts`).
  const gl = useThree((s) => s.gl);
  const attention = useRef({ yaw: 0, tilt: 0 });
  useEffect(() => {
    const html = document.documentElement;
    if (!html.hasAttribute('data-desktop-pet')) return;
    const ray = new THREE.Raycaster();
    const point = new THREE.Vector2();
    const hits: THREE.Intersection[] = [];
    function pick(e: MouseEvent) {
      const ndc = pointerNdc(e.clientX, e.clientY, gl.domElement.getBoundingClientRect());
      point.set(ndc.x, ndc.y);
      ray.setFromCamera(point, camera);
      hits.length = 0;
      rootRef.current?.traverseVisible(obj => {
        if (!hits.length && obj instanceof THREE.Mesh && obj.material.opacity > 0.1) {
          ray.intersectObject(obj, false, hits);
        }
      });
      html.toggleAttribute('data-pet-hit', hits.length > 0);
    }
    const events = ['mousemove', 'mousedown', 'mouseup'] as const;
    for (const name of events) window.addEventListener(name, pick, true);
    return () => {
      for (const name of events) window.removeEventListener(name, pick, true);
      html.removeAttribute('data-pet-hit');
    };
  }, [camera, gl]);
  const eyeRefs = useRef<Array<THREE.Group | null>>([null, null]);
  const mouthRef = useRef<THREE.Group>(null);
  // Where an eye press started (screen px), so pointerup can tell a press
  // from a drag without breaking the drag wiring.
  const eyePressRef = useRef<{ x: number; y: number } | null>(null);
  // Where a body press started (screen px), so pointerup can tell a pet
  // (a barely-moved body tap) from a drag. The eye press takes priority.
  const bodyPressRef = useRef<{ x: number; y: number } | null>(null);
  const mouthMeshRef = useRef<THREE.Mesh>(null);

  // --- Mood expression wiring: the pure mapping in ./expression.ts is
  // eased every frame toward the current mood's face target. ---
  const exprRef = useRef<MoodExpression>(createExpressionState());

  // --- Gaze wiring: pointer attention and idle drift, the pure damped
  // attention machine in ./gaze.ts stepped every frame. ---
  const gazeRef = useRef<GazeState>(
    createGazeState((Math.random() * 0x7fffffff) | 0),
  );
  const gazePointerRef = useRef<GazePointer>({ x: 0, y: 0, active: false });
  // Initialized synchronously from the media query so the first frame never
  // drifts under prefers-reduced-motion before the effect has committed.
  const reducedMotionRef = useRef<boolean>(reducedMotion ?? prefersReducedMotion());
  // Reusable world-space target for the eye aim: the head's actual position.
  const headWorldRef = useRef(new THREE.Vector3());
  // Listening level state: the eased 0..1 level driving the subtle mic/eye/
  // mouth reaction in the `listening` pose (./listen.ts).
  const listenLevelRef = useRef(0);
  const listenLevelGetterRef = useRef<(() => number) | null>(listenLevel);
  listenLevelGetterRef.current = listenLevel;

  // --- Juice wiring: the pure burst machine in ./juice.ts is stepped every
  // frame while a burst runs (the same pattern as the eat machine). ---
  const juiceRef = useRef<JuiceState>(createJuiceState());
  const juiceTokenRef = useRef(juice?.token ?? 0);
  const ringRef = useRef<THREE.Mesh>(null);
  const particlesRef = useRef<Array<THREE.Mesh | null>>([]);
  const orbitRefs = useRef<Array<THREE.Mesh | null>>([]);

  // Eased evolution scale: the body grows into the stage, never snaps.
  const evoScaleRef = useRef(evolution.scale);

  // The shared accent material (visor rim, eyes, headband strip, ear ring,
  // mic bar, halo, crown, orbiters): one instance so the per-frame glow
  // (mood x evolution x juice) and the error colour shift apply everywhere
  // at once. The error state shifts cyan to warning amber (state table).
  const accentMaterial = useMemo(
    () =>
      new THREE.MeshStandardMaterial({
        color: PALETTE.cyanGlow,
        emissive: PALETTE.cyanGlow,
        emissiveIntensity: 2.4,
        toneMapped: false,
        envMapIntensity: 0,
      }),
    [],
  );
  // The mic capsule bar has its own material: same accent colour (amber in
  // `error`, skin tint otherwise), but the `listening` state brightens it
  // (state table: "mic capsule bar brightens").
  const micMaterial = useMemo(
    () =>
      new THREE.MeshStandardMaterial({
        color: PALETTE.cyanGlow,
        emissive: PALETTE.cyanGlow,
        emissiveIntensity: 2.4,
        toneMapped: false,
        envMapIntensity: 0,
      }),
    [],
  );
  // Eye bloom (S1): a soft additive halo texture LIMITED to the two eyes —
  // no other part carries a halo. The radial gradient is generated once on a
  // small canvas (no asset, no dependency).
  const eyeBloomTexture = useMemo(() => {
    if (typeof document === 'undefined') return null;
    const size = 64;
    const canvas = document.createElement('canvas');
    canvas.width = size;
    canvas.height = size;
    const ctx = canvas.getContext('2d');
    if (!ctx) return null;
    const gradient = ctx.createRadialGradient(size / 2, size / 2, 0, size / 2, size / 2, size / 2);
    gradient.addColorStop(0, 'rgba(255,255,255,1)');
    gradient.addColorStop(0.32, 'rgba(255,255,255,0.5)');
    gradient.addColorStop(0.68, 'rgba(255,255,255,0.14)');
    gradient.addColorStop(1, 'rgba(255,255,255,0)');
    ctx.fillStyle = gradient;
    ctx.fillRect(0, 0, size, size);
    const texture = new THREE.CanvasTexture(canvas);
    texture.needsUpdate = true;
    return texture;
  }, []);
  const eyeBloomMaterial = useMemo(
    () =>
      new THREE.SpriteMaterial({
        map: eyeBloomTexture,
        color: PALETTE.cyanGlow,
        transparent: true,
        opacity: MATERIALS.eyeBloomOpacity,
        blending: THREE.AdditiveBlending,
        depthWrite: false,
        toneMapped: false,
      }),
    [eyeBloomTexture],
  );
  // The shared particle material (juice sparks): opacity is driven per frame.
  const particleMaterial = useMemo(
    () =>
      new THREE.MeshStandardMaterial({
        color: PALETTE.cyanGlow,
        emissive: PALETTE.cyanGlow,
        emissiveIntensity: 2,
        toneMapped: false,
        transparent: true,
        opacity: 0,
      }),
    [],
  );
  // The eat-the-prompt orb and its trailing sparks: tinted per frame with the
  // same accent colour as every other glow (skin accent, amber in `error`).
  const orbMaterial = useMemo(
    () =>
      new THREE.MeshStandardMaterial({
        color: PALETTE.cyanGlow,
        emissive: PALETTE.cyanGlow,
        emissiveIntensity: 3,
        toneMapped: false,
        transparent: true,
        opacity: 0.95,
      }),
    [],
  );
  const orbTrailMaterial = useMemo(
    () =>
      new THREE.MeshStandardMaterial({
        color: PALETTE.cyanGlow,
        emissive: PALETTE.cyanGlow,
        emissiveIntensity: 2,
        toneMapped: false,
        transparent: true,
        opacity: 0.45,
      }),
    [],
  );

  // Skin (D3): the shared particle material tints with the state + skin
  // accent (amber in `error`), so the sparks read as part of the palette.
  useEffect(() => {
    particleMaterial.color.set(accentColor);
    particleMaterial.emissive.set(accentColor);
  }, [accentColor, particleMaterial]);

  // --- Eat-the-prompt wiring: the pure machine in ./eat.ts is stepped
  // every frame while an eat runs and its pose applied to the scene here.
  const eatRef = useRef(createEatState());
  const eatTokenRef = useRef(eatToken);
  const eatOrbRef = useRef<THREE.Group>(null);
  const orbTrailRefs = useRef<Array<THREE.Mesh | null>>([null, null]);
  // The wide-open mouth cavity (prompt-open / listening reaction): shown while
  // the mouth is wide, hidden at the resting smile.
  const cavityRef = useRef<THREE.Group>(null);
  // Eased eye-widen factor: the eyes swell with excited anticipation while
  // the prompt panel is open (settled side-panel decision).
  const eyeWideRef = useRef(1);
  // Eased forward lean: `focused` leans slightly toward the work.
  const leanRef = useRef(0);
  // Deterministic reduced-motion override (visual validation). When set it
  // replaces the OS media query for every motion path in the scene.
  const reducedOverrideRef = useRef<boolean | null>(reducedMotion ?? null);
  reducedOverrideRef.current = reducedMotion ?? null;
  const isReducedMotion = (): boolean => reducedOverrideRef.current ?? prefersReducedMotion();

  useEffect(() => {
    if (eatToken === eatTokenRef.current) return;
    eatTokenRef.current = eatToken;
    eatRef.current = startEating(eatRef.current, isReducedMotion());
  }, [eatToken]);

  // Juice trigger: a new token starts a burst (the same token pattern as the
  // eat animation). Reduced motion keeps the glow pulse, drops the motion.
  useEffect(() => {
    if (!juice || juice.token === juiceTokenRef.current) return;
    juiceTokenRef.current = juice.token;
    juiceRef.current = triggerJuice(juiceRef.current, juice.kind, isReducedMotion());
  }, [juice]);

  // Sync the reduced-motion ref with an override (or back to the media query)
  // so turning `?pip-reduced-motion` on/off holds the eyes live.
  useEffect(() => {
    reducedMotionRef.current = reducedOverrideRef.current ?? prefersReducedMotion();
  }, [reducedMotion]);

  // Gaze input: the pointer position normalized to the viewport (+y up)
  // feeds the attention target; leaving the window or blurring it returns
  // the eyes to their idle drift. The reduced-motion preference is read live
  // so turning it on holds the eyes at rest.
  useEffect(() => {
    if (typeof window === 'undefined') return;
    const onPointerMove = (e: PointerEvent) => {
      // The same canvas-relative NDC as the hit-test: the docked pet canvas
      // is translated, so the window viewport would skew the gaze.
      const ndc = pointerNdc(e.clientX, e.clientY, gl.domElement.getBoundingClientRect());
      gazePointerRef.current = { x: ndc.x, y: ndc.y, active: true };
    };
    const onLeave = () => {
      gazePointerRef.current = { ...gazePointerRef.current, active: false };
    };
    const motionQuery =
      typeof window.matchMedia === 'function'
        ? window.matchMedia('(prefers-reduced-motion: reduce)')
        : null;
    const onMotionChange = () => {
      reducedMotionRef.current = reducedOverrideRef.current ?? (motionQuery?.matches ?? false);
    };
    onMotionChange();
    window.addEventListener('pointermove', onPointerMove);
    window.addEventListener('blur', onLeave);
    document.addEventListener('mouseleave', onLeave);
    motionQuery?.addEventListener?.('change', onMotionChange);
    return () => {
      window.removeEventListener('pointermove', onPointerMove);
      window.removeEventListener('blur', onLeave);
      document.removeEventListener('mouseleave', onLeave);
      motionQuery?.removeEventListener?.('change', onMotionChange);
    };
  }, [gl]);

  useFrame((_, delta) => {
    // Clamp the step so a backgrounded tab cannot fling the ball on return.
    const dt = Math.min(delta, 1 / 30);
    const zampa = zampaRef?.current ?? null;
    simRef.current = stepPhysics(simRef.current, pendingDragRef.current, dt);
    pendingDragRef.current = { dx: 0, dy: 0 };

    const s = simRef.current;
    const root = rootRef.current;

    // Mood expression: ease the face scalars toward the mood's target.
    exprRef.current = stepExpression(exprRef.current, expressionForMood(mood), dt);
    const expr = exprRef.current;

    // Evolution: ease the body scale toward the stage (an evolution reads as
    // a change, not a snap); the feet stay on the floor while it grows.
    evoScaleRef.current += (evolution.scale - evoScaleRef.current) * Math.min(1, dt * 4);
    const evoScale = evoScaleRef.current;

    // Juice: step the burst machine while a burst runs, derive its pose.
    if (juiceRef.current.kind !== null) {
      juiceRef.current = stepJuice(juiceRef.current, dt);
    }
    const jp = juicePose(juiceRef.current);

    // Accent glow: mood x evolution x state x juice boost; the error state
    // shifts the accent to warning amber (state table), and the active skin
    // (D3) tints the accent everywhere at once. The mic capsule bar shares
    // the colour but takes the state's mic boost (listening brightens it).
    // Listening level: the real STT capture level sampled from its getter (or
    // the documented preview-only pulse) reacts subtly on mic, eyes and
    // mouth; reduced motion holds the listening base pose steady.
    const reducedNow = isReducedMotion();
    let listenTarget = 0;
    if (resolvedState === 'listening' && !reducedNow) {
      listenTarget = listenPreview
        ? previewListeningLevel(performance.now())
        : (listenLevelGetterRef.current?.() ?? 0);
    }
    listenLevelRef.current = stepLevel(listenLevelRef.current, listenTarget, dt);
    const listen =
      resolvedState === 'listening'
        ? listeningReaction(listenLevelRef.current)
        : ZERO_LISTENING_REACTION;
    accentMaterial.color.set(accentColor);
    accentMaterial.emissive.copy(accentMaterial.color);
    accentMaterial.emissiveIntensity =
      2.4 * expr.glow * evolution.glow * (pose.glow + listen.glow) + jp.glowBoost;
    micMaterial.color.set(accentColor);
    micMaterial.emissive.copy(micMaterial.color);
    micMaterial.emissiveIntensity =
      2.4 * expr.glow * evolution.glow * (pose.micBoost + listen.micBoost) + jp.glowBoost;
    orbMaterial.color.set(accentColor);
    orbMaterial.emissive.set(accentColor);
    orbTrailMaterial.color.set(accentColor);
    orbTrailMaterial.emissive.set(accentColor);

    // State lean: `focused` leans slightly toward the work, eased.
    leanRef.current += (pose.lean - leanRef.current) * Math.min(1, dt * 6);

    if (root) {
      root.position.set(
        s.position.x,
        s.position.y + (reducedNow ? 0 : s.breathLift * pose.breathScale) + (evoScale - 1) * EVOLUTION_LAYOUT.liftPerScale,
        s.position.z,
      );
      // The eyes acquire the target first; the heavier shell follows, then
      // settles. A quiet off-beat head tilt keeps idle breathing asymmetric.
      const pointer = gazePointerRef.current;
      const idle = resolvedState === 'idle' && !dragRef.current.active;
      const yaw = pointer.active ? pointer.x * 0.14 : Math.sin(s.time * 0.84) * 0.038;
      const tilt = pointer.active ? -pointer.x * 0.065 : Math.sin(s.time * 1.42) * 0.024;
      const follow = attention.current;
      const blend = 1 - Math.exp(-dt * 4.5);
      follow.yaw = reducedNow ? 0 : follow.yaw + ((idle ? yaw : 0) - follow.yaw) * blend;
      follow.tilt = reducedNow ? 0 : follow.tilt + ((idle ? tilt : 0) - follow.tilt) * blend;
      root.rotation.y = follow.yaw;
      root.rotation.z = s.roll + follow.tilt;
      root.rotation.x = leanRef.current;
    }

    // Eat-the-prompt: step the pure eat machine while an eat is in
    // progress and derive its pose for this frame.
    if (eatPose(eatRef.current).active) {
      eatRef.current = stepEat(eatRef.current, dt);
    }
    const eat = eatPose(eatRef.current);

    // Blink: squash the eye pills vertically while a blink is in progress.
    // While speaking the eyes relax (partially closed, state table).
    const blink = !reducedNow && s.blinking
      ? Math.max(
          0.05,
          Math.abs(Math.cos((Math.PI * s.blinkPhase) / PHYSICS.blinkDurationSeconds)),
        )
      : 1;
    const relax = pose.eyeRelax;
    // Eye bloom: additive halo limited to the eyes, tinted with the state
    // accent and modulated by the glow and the blink (a closed eye dims).
    eyeBloomMaterial.color.set(accentColor);
    eyeBloomMaterial.opacity =
      MATERIALS.eyeBloomOpacity *
      Math.min(1, 0.55 + 0.45 * (expr.glow * evolution.glow)) *
      (0.35 + 0.65 * blink);
    // Excited anticipation: the eyes widen while the prompt panel is open
    // (and listening reads alert); the zampa effect widens them further with
    // the exaggerated mouth. The pose table carries the target, and the
    // listening level adds a subtle reaction.
    const zampaWiden = zampa && zampa.active ? 0.26 : 0;
    eyeWideRef.current +=
      (pose.eyeWiden + listen.eyeWiden + zampaWiden - eyeWideRef.current) * Math.min(1, dt * 8);
    // The mood expression scales the eyes on top of blink/relax/anticipation.
    const eyeX = eyeWideRef.current * expr.eyeWidth;
    const eyeY = blink * relax * eyeWideRef.current * expr.eyeHeight;
    // Gaze / attention: the eyes drift across the visor at idle and follow
    // the pointer with damped inertia; while the prompt panel is open they
    // stay in place (contract), and reduced motion holds them at rest
    // (./gaze.ts). The offsets are small angular shifts on the eye shell so
    // the pills stay over the visor.
    const gaze = stepGaze(
      gazeRef.current,
      {
        pointer: gazePointerRef.current,
        open: pose.steadyGaze,
        reducedMotion: reducedMotionRef.current,
      },
      dt,
    );
    gazeRef.current = gaze;
    // Aim the eyes at the head's actual world position, not the world
    // origin: the physics root translates under sway/breath, so aiming at
    // the origin would skew the gaze. At rest the root's world position is
    // the origin, so the aim matches the previous one exactly.
    if (root) root.getWorldPosition(headWorldRef.current);
    eyeRefs.current.forEach((eye, i) => {
      if (!eye) return;
      eye.scale.set(eyeX, eyeY, 1);
      const side = i === 0 ? -1 : 1;
      const phi = Math.PI / 2 + side * EYE_PHI_OFFSET + gaze.x;
      const theta = EYE_THETA - gaze.y;
      const [gx, gy, gz] = onSphere(EYE_SHELL, theta, phi);
      eye.position.set(gx, gy, gz);
      eye.lookAt(headWorldRef.current);
    });

    // Mouth: ease wide open while the prompt shell is up, back to the smile
    // at rest (the shell is the mouth opening wide). While speaking, the
    // speech articulation envelope (./speak.ts) drives the mouth instead; the
    // listening level adds a subtle openness reaction. The mood openness
    // scales the rest/panel target; the mood curve bends the smile (below).
    const mouth = mouthRef.current;
    if (mouth) {
      let target = (pose.mouthOpen + listen.mouthOpen) * expr.mouthOpen;
      let ease = 12;
      if (speech) {
        const art = speakAt(
          speech,
          performance.now(),
          reducedMotionRef.current,
          pose.mouthOpen * expr.mouthOpen,
        );
        target = art.mouthScale;
        ease = art.ease; // follow the articulation crisply
      }
      // While eating, the eat machine drives the mouth (it already eases).
      if (eat.active) {
        target = eat.mouthOpen;
        ease = 40;
      }
      // The zampa effect (S2) opens the mouth exaggeratedly wider: the wider
      // of the eat mouth and the zampa mouth wins, so the two machines never
      // fight and the mouth closes cleanly when both settle.
      if (zampa && zampa.active) {
        target = Math.max(target, zampa.mouthOpen);
        ease = 40;
      }
      const next = mouth.scale.x + (target - mouth.scale.x) * Math.min(1, dt * ease);
      mouth.scale.setScalar(next);
      // Prompt-open / listening reaction: the mouth scale reveals the wide
      // dark cavity (cyan rim, blue inner glow) and hides the smile arc. The
      // two layers are mutually exclusive (./expression.ts, mouthLayers): no
      // pink smile band shows under an open mouth in any state.
      const openFrac = Math.max(0, Math.min(1, (next - MOUTH_CAVITY_SCALE) / 1.2));
      const layers = mouthLayers(next);
      const cavity = cavityRef.current;
      if (cavity) {
        cavity.visible = layers.cavity;
        if (layers.cavity) {
          // The zampa mouth opens wider than the prompt-open cavity, bounded
          // so the silhouette stays inside the form's clear box.
          const zampaGape =
            zampa && zampa.active
              ? 1 +
                0.25 *
                  Math.max(
                    0,
                    Math.min(1, (next - MOUTH_CAVITY_SCALE) / (ZAMPA.mouthOpenWide - MOUTH_CAVITY_SCALE)),
                  )
              : 1;
          const opening = (0.35 + 0.65 * openFrac) * zampaGape;
          // Keep the open-mouth silhouette below the visor.
          cavity.scale.set(opening * 0.75, opening * 0.48, opening);
        }
      }
      const smile = mouthMeshRef.current;
      if (smile) smile.visible = layers.smile;
    }
    // The mouth curve: rotate the smile arc between smile (+1), flat (0)
    // and frown (-1) — the mood reads on the face, eased, never snapped.
    const mouthMesh = mouthMeshRef.current;
    if (mouthMesh) {
      // The state caps the mood curve: `error` flattens/frowns the mouth into
      // a concerned read while the amber glyph and accents carry the warning.
      const curve = Math.min(expr.curve, pose.mouthCurve);
      mouthMesh.rotation.z = Math.PI * 1.12 + ((1 - curve) / 2) * Math.PI;
    }

    // The swallow gulp squashes the body once vertically (and bulges
    // horizontally); the breath scale multiplies on top; the evolution
    // scale applies to the whole form.
    if (root) {
      // Breathing is scaled by the state (`focused` reduces it).
      const breath = reducedNow ? 1 : 1 + (s.breathScale - 1) * pose.breathScale;
      root.scale.set(
        breath * eat.squashXZ * evoScale,
        breath * eat.squashY * evoScale,
        breath * eat.squashXZ * evoScale,
      );
    }

    // Juice ring (C4, level-up): expands and fades around the body.
    const ring = ringRef.current;
    if (ring) {
      ring.visible = jp.ringOpacity > 0.01;
      if (ring.visible) {
        ring.scale.setScalar(jp.ringScale);
        (ring.material as THREE.MeshStandardMaterial).opacity = jp.ringOpacity;
      }
    }
    // Juice particles (C4): fly outward along their fixed directions, fade.
    const particlesVisible = jp.particleOpacity > 0.01;
    particleMaterial.opacity = jp.particleOpacity;
    particlesRef.current.forEach((particle, i) => {
      if (!particle) return;
      particle.visible = particlesVisible;
      if (!particlesVisible) return;
      const dir = PARTICLE_DIRS[i];
      particle.position.set(
        dir[0] * jp.particleSpread,
        dir[1] * jp.particleSpread,
        dir[2] * jp.particleSpread,
      );
      particle.scale.setScalar(0.5 + 0.5 * jp.particleOpacity);
    });
    // Orbiting sparks (C3, surge/zenith stages): a slow orbit around the body,
    // restrained by the shared EVOLUTION_LAYOUT tunables; reduced motion
    // holds the sparks at fixed positions (no orbit motion).
    orbitRefs.current.forEach((orbiter, i) => {
      if (!orbiter) return;
      const angle = reducedNow
        ? (i * 2 * Math.PI) / EVOLUTION_LAYOUT.orbiterCount
        : s.time * 1.2 + (i * 2 * Math.PI) / EVOLUTION_LAYOUT.orbiterCount;
      const bob = reducedNow
        ? 0
        : EVOLUTION_LAYOUT.orbiterBob * Math.sin(s.time * 2 + i * 2.1);
      orbiter.position.set(
        Math.cos(angle) * EVOLUTION_LAYOUT.orbiterRadius,
        bob,
        Math.sin(angle) * EVOLUTION_LAYOUT.orbiterRadius,
      );
    });

    // The prompt orb: a glowing blob flying from the panel side into the
    // mouth, absorbed as `absorb` ramps; two lagging sparks trail it.
    const orb = eatOrbRef.current;
    if (orb) {
      const from =
        typeof window !== 'undefined' && window.innerWidth < PANEL_SIDE_BREAKPOINT
          ? ORB_FROM_BOTTOM
          : ORB_FROM_SIDE;
      const visible = eat.active && eat.absorb < 1;
      orb.visible = visible;
      if (visible) {
        const [ox, oy, oz] = orbPoint(from, mouthPos, eat.absorb);
        orb.position.set(ox, oy, oz);
        const pulse = 0.9 + 0.1 * Math.sin(eatRef.current.phaseTime * 40);
        orb.scale.setScalar(Math.max(0.05, 1 - 0.85 * eat.absorb) * pulse);
      }
      const trailAbsorb = [eat.absorb - 0.15, eat.absorb - 0.3];
      orbTrailRefs.current.forEach((trail, i) => {
        if (!trail) return;
        const t = trailAbsorb[i];
        const show = eat.active && t > 0 && t < 1;
        trail.visible = show;
        if (show) {
          const [tx, ty, tz] = orbPoint(from, mouthPos, t);
          trail.position.set(tx, ty, tz);
          trail.scale.setScalar(Math.max(0.05, 1 - 0.85 * t));
        }
      });
    }
  });

  const onPointerDown = (e: ThreeEvent<PointerEvent>) => {
    e.stopPropagation();
    (e.target as Element | null)?.setPointerCapture?.(e.pointerId);
    dragRef.current = { active: true, x: e.clientX, y: e.clientY };
    // Record where the body press started: a barely-moved release that did
    // not start on an eye is a pet (the care interaction). The eye press
    // takes priority in endDrag.
    bodyPressRef.current = { x: e.clientX, y: e.clientY };
  };
  const onPointerMove = (e: ThreeEvent<PointerEvent>) => {
    if (!dragRef.current.active) return;
    // Screen drag mapped to scene units; y is inverted (screen y grows down).
    pendingDragRef.current.dx +=
      (e.clientX - dragRef.current.x) * PHYSICS.dragPixelScale;
    pendingDragRef.current.dy +=
      -(e.clientY - dragRef.current.y) * PHYSICS.dragPixelScale;
    dragRef.current.x = e.clientX;
    dragRef.current.y = e.clientY;
  };
  const endDrag = (e?: ThreeEvent<PointerEvent>) => {
    dragRef.current.active = false;
    // A pointerup that barely moved after starting on an eye is a press on
    // that eye, not a drag. Anything else leaves drag alone.
    const press = eyePressRef.current;
    const bodyPress = bodyPressRef.current;
    eyePressRef.current = null;
    bodyPressRef.current = null;
    if (press && e && onEyePress) {
      const dx = e.clientX - press.x;
      const dy = e.clientY - press.y;
      if (dx * dx + dy * dy <= 64) onEyePress(); // <= 8px of travel
    } else if (bodyPress && e && onPetPress) {
      // A body tap (not an eye press, barely moved) is a pet: the care
      // interaction — love mood + bond. The eye press takes priority; it is
      // the prompt-panel toggle.
      const dx = e.clientX - bodyPress.x;
      const dy = e.clientY - bodyPress.y;
      if (dx * dx + dy * dy <= 64) onPetPress();
    }
  };

  return (
    <group
      ref={rootRef}
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={endDrag}
      onPointerLeave={endDrag}
    >
      {/* body — glossy white sphere, rests on the feet, not flat on the floor */}
      <mesh castShadow receiveShadow>
        <sphereGeometry args={[R, 64, 64]} />
        <meshPhysicalMaterial
          color={skin?.palette.body ?? PALETTE.bodyWhite}
          roughness={MATERIALS.bodyRoughness}
          metalness={0.02}
          clearcoat={MATERIALS.bodyClearcoat}
          clearcoatRoughness={MATERIALS.bodyClearcoatRoughness}
          envMapIntensity={MATERIALS.bodyEnvIntensity}
        />
      </mesh>

      {/* visor — dark glossy faceplate with a thin cyan rim light along its edge */}
      <mesh geometry={visorRimGeo} material={accentMaterial} />
      <mesh geometry={visorGeo} castShadow onPointerDown={(e) => {
        eyePressRef.current = { x: e.clientX, y: e.clientY };
      }}>
        <meshPhysicalMaterial
          color={skin?.palette.visor ?? PALETTE.visorDark}
          roughness={MATERIALS.visorRoughness}
          metalness={0.05}
          clearcoat={MATERIALS.visorClearcoat}
          clearcoatRoughness={MATERIALS.visorClearcoatRoughness}
          envMapIntensity={MATERIALS.visorEnvIntensity}
        />
      </mesh>

      {/* eyes — exactly two glowing cyan vertical pills, tilted outward, no pupils */}
      {([
        ['eyeLeft', eyeLeftPos, -1] as const,
        ['eyeRight', eyeRightPos, 1] as const,
      ]).map(([id, pos, side], i) => (
        <group
          key={id}
          position={pos}
          ref={(g) => {
            eyeRefs.current[i] = g;
          }}
          onUpdate={(g) => g.lookAt(0, 0, 0)}
          onPointerDown={(e) => {
            // Record the press; do NOT stopPropagation so the root still
            // starts its drag. The press is confirmed on pointerup.
            eyePressRef.current = { x: e.clientX, y: e.clientY };
          }}
        >
          {eyeBloomTexture !== null && (
            <sprite
              position={[0, 0, -0.02]}
              scale={[MATERIALS.eyeBloomRadius, MATERIALS.eyeBloomRadius * 1.35, 1]}
              material={eyeBloomMaterial}
            />
          )}
          <mesh rotation-z={side * 0.12} material={accentMaterial}>
            <capsuleGeometry args={[EYE_RADIUS, EYE_LENGTH, 8, 20]} />
          </mesh>
        </group>
      ))}

      {/* eat-the-prompt orb — the glowing prompt blob flying into the mouth
          while the eat machine runs (hidden otherwise) */}
      <group ref={eatOrbRef} visible={false}>
        <mesh material={orbMaterial}>
          <sphereGeometry args={[0.16, 20, 20]} />
        </mesh>
      </group>
      {[0, 1].map((i) => (
        <mesh
          key={i}
          ref={(m) => {
            orbTrailRefs.current[i] = m;
          }}
          visible={false}
          material={orbTrailMaterial}
        >
          <sphereGeometry args={[0.1 - i * 0.04, 16, 16]} />
        </mesh>
      ))}

      {/* mouth — small pink/lilac smile below and centred on the visor;
          the group scales wide open while the prompt panel is up, and the
          eat machine drives it while the ball eats the sent prompt. The
          mood curve bends the arc between smile and frown (eased). */}
      <group ref={mouthRef} position={mouthPos}>
        <mesh ref={mouthMeshRef} rotation-x={-0.2} rotation-z={Math.PI * 1.12}>
          <torusGeometry args={[0.14, 0.032, 12, 40, Math.PI * 0.76]} />
          {/* The mouth reads the shared state accent: smile pink / skin mouth
              at rest, warning amber in `error` (whole error pose coherent). */}
          <meshStandardMaterial
            color={mouthColorFor(warn, skin?.palette.mouth ?? null)}
            emissive={mouthColorFor(warn, skin?.palette.mouth ?? null)}
            emissiveIntensity={1.4}
            toneMapped={false}
            envMapIntensity={0}
          />
        </mesh>
      </group>

      {/* wide-open mouth cavity (prompt-open / listening reaction): a dark
          cavity with a bright cyan glowing rim and a soft blue glow inside its
          bottom (contract, "Mouth"). Revealed per frame while the mouth is
          wide; hidden at the resting smile. */}
      <group ref={cavityRef} position={onSphere(1.055, 1.925, Math.PI / 2)} visible={false}>
        <mesh scale={[1, 1.22, 0.45]}>
          <sphereGeometry args={[0.34, 32, 24]} />
          <meshStandardMaterial color="#05070d" roughness={0.5} metalness={0.1} envMapIntensity={0.12} />
        </mesh>
        <mesh position={[0, 0, 0.05]} material={accentMaterial}>
          <torusGeometry args={[0.32, 0.034, 12, 48]} />
        </mesh>
        <mesh position={[0, -0.14, 0.12]}>
          <sphereGeometry args={[0.19, 20, 16]} />
          <meshBasicMaterial color="#1e6dff" transparent opacity={0.45} toneMapped={false} />
        </mesh>
      </group>

      {/* juice ring (C4, level-up): an expanding, fading halo around the body */}
      <mesh ref={ringRef} visible={false} rotation-x={Math.PI / 2}>
        <torusGeometry args={[1.15, 0.02, 8, 72]} />
        <meshStandardMaterial
          color={accentColor}
          emissive={accentColor}
          emissiveIntensity={2.4}
          toneMapped={false}
          transparent
          opacity={0}
        />
      </mesh>

      {/* juice particles (C4): a spark shell flying outward on XP gain /
          care / level-up (hidden when no burst runs; dropped under reduced
          motion by the pure machine) */}
      {PARTICLE_DIRS.map((_, i) => (
        <mesh
          key={i}
          ref={(m) => {
            particlesRef.current[i] = m;
          }}
          visible={false}
          material={particleMaterial}
        >
          <sphereGeometry args={[0.05, 10, 10]} />
        </mesh>
      ))}

      {/* orbiting sparks (C3, surge/zenith stages): a slow orbit around the body */}
      {evolution.orbiters &&
        Array.from({ length: EVOLUTION_LAYOUT.orbiterCount }, (_, i) => (
          <mesh
            key={i}
            ref={(m) => {
              orbitRefs.current[i] = m;
            }}
            material={accentMaterial}
          >
            <sphereGeometry args={[EVOLUTION_LAYOUT.orbiterSize, 12, 12]} />
          </mesh>
        ))}

      {/* halo (C3, pulse/surge stages): a restrained glowing ring floating
          above the head, inside the camera frame (./layout.ts) */}
      {evolution.accessory === 'halo' && (
        <mesh
          position={[0, EVOLUTION_LAYOUT.haloY, 0]}
          rotation-x={Math.PI / 2}
          material={accentMaterial}
        >
          <torusGeometry
            args={[EVOLUTION_LAYOUT.haloRadius, EVOLUTION_LAYOUT.haloTube, 12, 48]}
          />
        </mesh>
      )}

      {/* crown (C3, zenith stage): a restrained glowing band with three points */}
      {evolution.accessory === 'crown' && (
        <group position={[0, EVOLUTION_LAYOUT.crownY, 0]}>
          <mesh rotation-x={Math.PI / 2} material={accentMaterial}>
            <torusGeometry
              args={[EVOLUTION_LAYOUT.crownRadius, EVOLUTION_LAYOUT.crownTube, 12, 40]}
            />
          </mesh>
          {Array.from({ length: 3 }, (_, i) => {
            const angle = (i * 2 * Math.PI) / 3 + Math.PI / 6;
            return (
              <mesh
                key={i}
                position={[
                  Math.cos(angle) * EVOLUTION_LAYOUT.crownRadius,
                  EVOLUTION_LAYOUT.crownConeY,
                  Math.sin(angle) * EVOLUTION_LAYOUT.crownRadius,
                ]}
                material={accentMaterial}
              >
                <coneGeometry
                  args={[EVOLUTION_LAYOUT.crownConeRadius, EVOLUTION_LAYOUT.crownConeHeight, 8]}
                />
              </mesh>
            );
          })}
        </group>
      )}

      {/* headband — charcoal arc over the top with a thin cyan light strip */}
      <mesh rotation-z={Math.PI * 0.12} castShadow>
        <torusGeometry args={[1.05, 0.055, 14, 64, Math.PI * 0.76]} />
        <meshStandardMaterial
          color={PALETTE.charcoal}
          roughness={MATERIALS.hardwareRoughness}
          metalness={MATERIALS.hardwareMetalness}
          envMapIntensity={0.45}
        />
      </mesh>
      <mesh rotation-z={Math.PI * 0.15} position-z={0.05} material={accentMaterial}>
        <torusGeometry args={[1.05, 0.014, 8, 64, Math.PI * 0.7]} />
      </mesh>

      {/* ear cups — two dark rounded cups clamped on the sides */}
      <mesh position={[-1.0, 0.02, 0]} rotation-z={Math.PI / 2} castShadow>
        <cylinderGeometry args={[0.3, 0.3, 0.18, 32]} />
        <meshStandardMaterial
          color={PALETTE.charcoal}
          roughness={MATERIALS.hardwareRoughness}
          metalness={MATERIALS.hardwareMetalness}
          envMapIntensity={0.45}
        />
      </mesh>
      <mesh position={[1.0, 0.02, 0]} rotation-z={Math.PI / 2} castShadow>
        <cylinderGeometry args={[0.3, 0.3, 0.18, 32]} />
        <meshStandardMaterial
          color={PALETTE.charcoal}
          roughness={MATERIALS.hardwareRoughness}
          metalness={MATERIALS.hardwareMetalness}
          envMapIntensity={0.45}
        />
      </mesh>
      {/* the visible ear cup carries a bright cyan glowing ring around a dark centre */}
      <mesh position={[1.1, 0.02, 0]} rotation-y={Math.PI / 2} material={accentMaterial}>
        <torusGeometry args={[0.2, 0.028, 12, 48]} />
      </mesh>

      {/* boom mic — dark arm from the right ear cup ending in a capsule with a glowing cyan bar */}
      <mesh geometry={micGeo} castShadow>
        <meshStandardMaterial
          color={PALETTE.charcoal}
          roughness={MATERIALS.hardwareRoughness}
          metalness={MATERIALS.hardwareMetalness}
          envMapIntensity={0.45}
        />
      </mesh>
      <group position={[0.5, -0.645, 0.82]} quaternion={micEndQuat}>
        <mesh castShadow>
          <capsuleGeometry args={[0.07, 0.09, 8, 16]} />
          <meshStandardMaterial
            color={PALETTE.visorDark}
            roughness={0.36}
            metalness={0.3}
            envMapIntensity={0.35}
          />
        </mesh>
      </group>
      <mesh position={[0.5, -0.63, 0.9]} material={micMaterial}>
        <boxGeometry args={[0.02, 0.13, 0.016]} />
      </mesh>

      {/* warning glyph — a small amber "!" on the visor, only in `error` */}
      {warn && (
        <group position={[0, 0.24, 1.09]}>
          <mesh>
            <boxGeometry args={[0.05, 0.17, 0.02]} />
            <meshStandardMaterial
              color={PALETTE.warningAmber}
              emissive={PALETTE.warningAmber}
              {...glowMaterialProps}
            />
          </mesh>
          <mesh position={[0, -0.14, 0]}>
            <boxGeometry args={[0.05, 0.05, 0.02]} />
            <meshStandardMaterial
              color={PALETTE.warningAmber}
              emissive={PALETTE.warningAmber}
              {...glowMaterialProps}
            />
          </mesh>
        </group>
      )}

      {/* feet — two small dark hemispherical feet, angled outward like little shoes */}
      {([-1, 1] as const).map((side) => (
        <mesh
          key={side}
          position={[side * 0.45, FLOOR_Y, 0.06]}
          rotation-z={-side * 0.25}
          scale={[1, 0.85, 1.3]}
          castShadow
        >
          <sphereGeometry args={[0.3, 24, 16, 0, Math.PI * 2, 0, Math.PI / 2]} />
          <meshStandardMaterial
            color={PALETTE.feetDark}
            roughness={MATERIALS.feetRoughness}
            metalness={MATERIALS.feetMetalness}
            envMapIntensity={0.3}
          />
        </mesh>
      ))}

      {/* idle energy ticks — two short cyan marks floating off the upper-left
          of the head; hidden in `focused` and the other non-idle states */}
      {pose.ticksVisible && (
        <>
          <mesh position={[-1.18, 1.02, 0.25]} rotation-z={0.5} material={accentMaterial}>
            <boxGeometry args={[0.045, 0.17, 0.045]} />
          </mesh>
          <mesh position={[-1.44, 0.7, 0.12]} rotation-z={-0.4} material={accentMaterial}>
            <boxGeometry args={[0.035, 0.13, 0.035]} />
          </mesh>
        </>
      )}
    </group>
  );
}