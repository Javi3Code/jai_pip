import { useMemo, useRef } from 'react';
import * as THREE from 'three';
import { useFrame, type ThreeEvent } from '@react-three/fiber';

import { PALETTE, PHYSICS, PROPORTIONS } from './contract.ts';
import { createPhysicsState, stepPhysics, type PhysicsState } from './physics.ts';
import { speechOpenFactor } from '../tts/rhythm.ts';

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

/** Rounded-rectangle shape centred at (0, cy), corner radius r. */
function roundedRectShape(w: number, h: number, r: number, cy: number): THREE.Shape {
  const s = new THREE.Shape();
  const x = -w / 2;
  const y = cy - h / 2;
  s.moveTo(x + r, y);
  s.lineTo(x + w - r, y);
  s.quadraticCurveTo(x + w, y, x + w, y + r);
  s.lineTo(x + w, y + h - r);
  s.quadraticCurveTo(x + w, y + h, x + w - r, y + h);
  s.lineTo(x + r, y + h);
  s.quadraticCurveTo(x, y + h, x, y + h - r);
  s.lineTo(x, y + r);
  s.quadraticCurveTo(x, y, x + r, y);
  return s;
}

/**
 * Extruded rounded rectangle bent onto a spherical shell of `shellRadius`,
 * so the visor plate hugs the body instead of floating in front of it.
 */
function curvedPlateGeometry(
  w: number,
  h: number,
  r: number,
  cy: number,
  depth: number,
  shellRadius: number,
): THREE.ExtrudeGeometry {
  const geo = new THREE.ExtrudeGeometry(roundedRectShape(w, h, r, cy), {
    depth,
    bevelEnabled: false,
    curveSegments: 24,
  });
  const pos = geo.getAttribute('position') as THREE.BufferAttribute;
  const v = new THREE.Vector3();
  const dir = new THREE.Vector3();
  for (let i = 0; i < pos.count; i++) {
    v.fromBufferAttribute(pos, i);
    const rho2 = v.x * v.x + v.y * v.y;
    const zBase = Math.sqrt(Math.max(shellRadius * shellRadius - rho2, 0.01));
    dir.set(v.x, v.y, zBase).normalize();
    const rad = shellRadius + (v.z - depth / 2);
    pos.setXYZ(i, dir.x * rad, dir.y * rad, dir.z * rad);
  }
  pos.needsUpdate = true;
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

const glowMaterialProps = {
  emissiveIntensity: 2.4,
  toneMapped: false,
} as const;

/**
 * Warning accent for the mascot `error` state (design/pip-mascot.md, state
 * table): the cyan accents — eye glow, visor rim, mic bar, HUD dot — shift
 * to a warning amber/red. The contract palette lives in ./contract.ts (PIP-06,
 * untouched), so the warning colour is local to the error rendering.
 */
const WARNING_AMBER = '#ffb020';

export interface MascotProps {
  /**
   * Called when an eye pill is pressed (a click, not a drag) — the prompt
   * shell opens/closes (PIP-07 T1, S1). Optional so the rest pose keeps
   * working without it.
   */
  onEyePress?: () => void;
  /** When true the mouth opens wide for the prompt shell (S2). */
  mouthOpen?: boolean;
  /**
   * When true the mascot is in the `error` state (PIP-08 T1, S4): the cyan
   * accents shift to warning amber and a warning glyph appears in the visor.
   * Recovery is an interaction with the mascot (visor press / pill press),
   * not a control on the error state itself.
   */
  error?: boolean;
  /**
   * Drives the `speaking` state (PIP-09 T1, S2): while present the mouth
   * animates open/closed with the speech rhythm (a deterministic oscillation
   * driven by the audio duration, not a baked constant) and the eyes relax.
   * Additive like `error` — the rest pose and physics are untouched.
   */
  speech?: SpeechDrive | null;
}

/**
 * The current utterance: its audio duration and the wall-clock timestamp it
 * started at (performance.now()), so the scene can sample the rhythm every
 * frame from the pure helper in ../tts/rhythm.ts.
 */
export interface SpeechDrive {
  /** Audio duration of the utterance in ms (finite, > 0). */
  durationMs: number;
  /** performance.now() timestamp when the utterance started. */
  startedAtMs: number;
}

export function Mascot({ onEyePress, mouthOpen = false, error = false, speech = null }: MascotProps = {}) {
  const visorGeo = useMemo(
    () => curvedPlateGeometry(VISOR_W, VISOR_H, VISOR_R, VISOR_CY, 0.09, 1.015),
    [],
  );
  const visorRimGeo = useMemo(
    () =>
      curvedPlateGeometry(
        VISOR_W + 0.08,
        VISOR_H + 0.08,
        VISOR_R + 0.03,
        VISOR_CY,
        0.1,
        1.008,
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

  // Error state: cyan accents shift to warning amber (S4).
  const accent = error ? WARNING_AMBER : PALETTE.cyanGlow;

  // --- Physics wiring (PIP-06 T2): the pure simulation in ./physics.ts is
  // stepped every frame and its state applied to the scene here. ---
  const simRef = useRef<PhysicsState>(
    createPhysicsState((Math.random() * 0x7fffffff) | 0),
  );
  const pendingDragRef = useRef({ dx: 0, dy: 0 });
  const dragRef = useRef({ active: false, x: 0, y: 0 });
  const rootRef = useRef<THREE.Group>(null);
  const eyeRefs = useRef<Array<THREE.Group | null>>([null, null]);
  const mouthRef = useRef<THREE.Group>(null);
  // Where an eye press started (screen px), so pointerup can tell a press
  // from a drag without breaking the drag wiring.
  const eyePressRef = useRef<{ x: number; y: number } | null>(null);

  useFrame((_, delta) => {
    // Clamp the step so a backgrounded tab cannot fling the ball on return.
    const dt = Math.min(delta, 1 / 30);
    simRef.current = stepPhysics(simRef.current, pendingDragRef.current, dt);
    pendingDragRef.current = { dx: 0, dy: 0 };

    const s = simRef.current;
    const root = rootRef.current;
    if (root) {
      root.position.set(s.position.x, s.position.y + s.breathLift, s.position.z);
      root.rotation.z = s.roll;
      root.scale.setScalar(s.breathScale);
    }

    // Blink: squash the eye pills vertically while a blink is in progress.
    // While speaking the eyes relax (partially closed, S2 state table).
    const blink = s.blinking
      ? Math.max(
          0.05,
          Math.abs(Math.cos((Math.PI * s.blinkPhase) / PHYSICS.blinkDurationSeconds)),
        )
      : 1;
    const relax = speech ? 0.62 : 1;
    for (const eye of eyeRefs.current) {
      eye?.scale.set(1, blink * relax, 1);
    }

    // Mouth: ease wide open while the prompt shell is up, back to the smile
    // at rest (PIP-07, S2: the shell is the mouth opening wide). While
    // speaking, the speech rhythm drives the mouth instead (PIP-09, S2).
    const mouth = mouthRef.current;
    if (mouth) {
      let target = mouthOpen ? 2.6 : 1;
      let ease = 12;
      if (speech) {
        const open = speechOpenFactor(
          performance.now() - speech.startedAtMs,
          speech.durationMs,
        );
        target = 1 + open * 1.7;
        ease = 30; // follow the rhythm crisply
      }
      const next = mouth.scale.x + (target - mouth.scale.x) * Math.min(1, dt * ease);
      mouth.scale.setScalar(next);
    }
  });

  const onPointerDown = (e: ThreeEvent<PointerEvent>) => {
    e.stopPropagation();
    (e.target as Element | null)?.setPointerCapture?.(e.pointerId);
    dragRef.current = { active: true, x: e.clientX, y: e.clientY };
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
    // that eye, not a drag (PIP-07, S1). Anything else leaves drag alone.
    const press = eyePressRef.current;
    eyePressRef.current = null;
    if (press && e && onEyePress) {
      const dx = e.clientX - press.x;
      const dy = e.clientY - press.y;
      if (dx * dx + dy * dy <= 64) onEyePress(); // <= 8px of travel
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
          color={PALETTE.bodyWhite}
          roughness={0.18}
          metalness={0.05}
          clearcoat={0.9}
          clearcoatRoughness={0.25}
        />
      </mesh>

      {/* visor — dark glossy faceplate with a thin cyan rim light along its edge */}
      <mesh geometry={visorRimGeo}>
        <meshStandardMaterial
          color={accent}
          emissive={accent}
          {...glowMaterialProps}
        />
      </mesh>
      <mesh geometry={visorGeo} castShadow>
        <meshPhysicalMaterial
          color={PALETTE.visorDark}
          roughness={0.12}
          metalness={0.1}
          clearcoat={1}
          clearcoatRoughness={0.1}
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
          <mesh rotation-z={side * 0.12}>
            <capsuleGeometry args={[EYE_RADIUS, EYE_LENGTH, 8, 20]} />
            <meshStandardMaterial
              color={accent}
              emissive={accent}
              {...glowMaterialProps}
            />
          </mesh>
        </group>
      ))}

      {/* mouth — small pink/lilac smile below and centred on the visor;
          the group scales wide open while the prompt shell is up */}
      <group ref={mouthRef} position={mouthPos}>
        <mesh rotation-x={-0.2} rotation-z={Math.PI * 1.12}>
          <torusGeometry args={[0.14, 0.032, 12, 40, Math.PI * 0.76]} />
          <meshStandardMaterial
            color={PALETTE.smilePink}
            emissive={PALETTE.smilePink}
            emissiveIntensity={1.4}
            toneMapped={false}
          />
        </mesh>
      </group>

      {/* headband — charcoal arc over the top with a thin cyan light strip */}
      <mesh rotation-z={Math.PI * 0.12} castShadow>
        <torusGeometry args={[1.05, 0.055, 14, 64, Math.PI * 0.76]} />
        <meshStandardMaterial color={PALETTE.charcoal} roughness={0.5} metalness={0.2} />
      </mesh>
      <mesh rotation-z={Math.PI * 0.15} position-z={0.05}>
        <torusGeometry args={[1.05, 0.014, 8, 64, Math.PI * 0.7]} />
        <meshStandardMaterial
          color={PALETTE.cyanGlow}
          emissive={PALETTE.cyanGlow}
          {...glowMaterialProps}
        />
      </mesh>

      {/* ear cups — two dark rounded cups clamped on the sides */}
      <mesh position={[-1.0, 0.02, 0]} rotation-z={Math.PI / 2} castShadow>
        <cylinderGeometry args={[0.3, 0.3, 0.18, 32]} />
        <meshStandardMaterial color={PALETTE.charcoal} roughness={0.45} metalness={0.25} />
      </mesh>
      <mesh position={[1.0, 0.02, 0]} rotation-z={Math.PI / 2} castShadow>
        <cylinderGeometry args={[0.3, 0.3, 0.18, 32]} />
        <meshStandardMaterial color={PALETTE.charcoal} roughness={0.45} metalness={0.25} />
      </mesh>
      {/* the visible ear cup carries a bright cyan glowing ring around a dark centre */}
      <mesh position={[1.1, 0.02, 0]} rotation-y={Math.PI / 2}>
        <torusGeometry args={[0.2, 0.028, 12, 48]} />
        <meshStandardMaterial
          color={PALETTE.cyanGlow}
          emissive={PALETTE.cyanGlow}
          {...glowMaterialProps}
        />
      </mesh>

      {/* boom mic — dark arm from the right ear cup ending in a capsule with a glowing cyan bar */}
      <mesh geometry={micGeo} castShadow>
        <meshStandardMaterial color={PALETTE.charcoal} roughness={0.5} metalness={0.3} />
      </mesh>
      <group position={[0.5, -0.645, 0.82]} quaternion={micEndQuat}>
        <mesh castShadow>
          <capsuleGeometry args={[0.07, 0.09, 8, 16]} />
          <meshStandardMaterial color={PALETTE.visorDark} roughness={0.4} metalness={0.3} />
        </mesh>
      </group>
      <mesh position={[0.5, -0.63, 0.9]}>
        <boxGeometry args={[0.02, 0.13, 0.016]} />
        <meshStandardMaterial
          color={accent}
          emissive={accent}
          {...glowMaterialProps}
        />
      </mesh>

      {/* warning glyph — a small amber "!" on the visor, only in `error` */}
      {error && (
        <group position={[0, 0.24, 1.09]}>
          <mesh>
            <boxGeometry args={[0.05, 0.17, 0.02]} />
            <meshStandardMaterial
              color={WARNING_AMBER}
              emissive={WARNING_AMBER}
              {...glowMaterialProps}
            />
          </mesh>
          <mesh position={[0, -0.14, 0]}>
            <boxGeometry args={[0.05, 0.05, 0.02]} />
            <meshStandardMaterial
              color={WARNING_AMBER}
              emissive={WARNING_AMBER}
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
          <meshStandardMaterial color={PALETTE.feetDark} roughness={0.6} metalness={0.1} />
        </mesh>
      ))}

      {/* idle energy ticks — two short cyan marks floating off the upper-left of the head */}
      <mesh position={[-1.18, 1.02, 0.25]} rotation-z={0.5}>
        <boxGeometry args={[0.045, 0.17, 0.045]} />
        <meshStandardMaterial
          color={PALETTE.cyanGlow}
          emissive={PALETTE.cyanGlow}
          {...glowMaterialProps}
        />
      </mesh>
      <mesh position={[-1.44, 0.7, 0.12]} rotation-z={-0.4}>
        <boxGeometry args={[0.035, 0.13, 0.035]} />
        <meshStandardMaterial
          color={PALETTE.cyanGlow}
          emissive={PALETTE.cyanGlow}
          {...glowMaterialProps}
        />
      </mesh>
    </group>
  );
}