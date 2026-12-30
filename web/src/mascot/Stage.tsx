import { useEffect } from 'react';
import * as THREE from 'three';
import { useThree } from '@react-three/fiber';
import { RoomEnvironment } from 'three/examples/jsm/environments/RoomEnvironment.js';

import { MATERIALS, PALETTE } from './contract.ts';

/**
 * The dark stage: deep navy background, floor that catches the contact
 * shadow, cool key light from the upper left, a warm floor bounce and a
 * soft studio environment so the glossy shell reads as a product, not a
 * flat sphere (design/pip-mascot.md, "Visual contract" — palette and
 * material read; wave 4 polish, S1).
 */
export function Stage() {
  // Desktop-pet mode: the Electron shell's preload sets `data-desktop-pet`
  // on <html>. The window is transparent, so the opaque stage elements (the
  // navy clear colour, the fog, the floor plane and the contact-shadow blob)
  // are skipped and the desktop shows through — only the mascot and its UI
  // float (S2). Lights and the environment are kept so the mascot reads the
  // same. In a plain browser the attribute is absent and the dark stage
  // renders as before.
  const desktopPet = document.documentElement.hasAttribute('data-desktop-pet');
  const gl = useThree((state) => state.gl);
  const scene = useThree((state) => state.scene);

  // Studio environment (three's own RoomEnvironment, no new dependency):
  // soft image-based lighting that gives the white shell believable
  // shading and the visor a subtle reflection. Built once per renderer.
  useEffect(() => {
    const pmrem = new THREE.PMREMGenerator(gl);
    const room = new RoomEnvironment();
    const env = pmrem.fromScene(room, 0.04);
    scene.environment = env.texture;
    scene.environmentIntensity = MATERIALS.environmentIntensity;
    return () => {
      if (scene.environment === env.texture) scene.environment = null;
      env.dispose();
      room.dispose();
      pmrem.dispose();
    };
  }, [gl, scene]);

  return (
    <>
      {!desktopPet && <color attach="background" args={[PALETTE.backgroundNavy]} />}
      {!desktopPet && <fog attach="fog" args={[PALETTE.backgroundNavy, 9, 18]} />}

      {/* Soft fill so the dark side never goes fully black. */}
      <ambientLight intensity={0.3} />

      {/* Cool key light from the upper left; casts the contact shadow. */}
      <directionalLight
        position={[-4, 5, 3.5]}
        intensity={2.2}
        color={PALETTE.keyLightCool}
        castShadow
        shadow-mapSize={[1024, 1024]}
        shadow-camera-left={-4}
        shadow-camera-right={4}
        shadow-camera-top={4}
        shadow-camera-bottom={-4}
        shadow-camera-near={0.5}
        shadow-camera-far={16}
        shadow-bias={-0.0004}
      />

      {/* Warm bounce from the floor. */}
      <directionalLight
        position={[0, -3, 2.5]}
        intensity={0.55}
        color={PALETTE.floorBounceWarm}
      />

      {/* Faint cool rim from behind-right for the glossy satin read. */}
      <directionalLight
        position={[3, 2, -4]}
        intensity={0.7}
        color={PALETTE.cyanGlow}
      />

      {/* Floor: slightly lighter than the background so the shadow reads.
          Skipped in desktop-pet mode — an opaque floor would defeat the
          transparent window. */}
      {!desktopPet && (
        <mesh rotation-x={-Math.PI / 2} position-y={-1.3} receiveShadow>
          <planeGeometry args={[40, 40]} />
          <meshStandardMaterial color="#0d1524" roughness={0.95} metalness={0} />
        </mesh>
      )}

      {/* Soft contact-shadow blob directly under the ball (desktop-pet mode
          skips it too: it would read as a dark smudge over the desktop). */}
      {!desktopPet && (
        <mesh rotation-x={-Math.PI / 2} position-y={-1.294}>
          <circleGeometry args={[1.15, 48]} />
          <meshBasicMaterial color="#000000" transparent opacity={0.32} />
        </mesh>
      )}
    </>
  );
}
