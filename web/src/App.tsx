import { Canvas } from '@react-three/fiber';

import { Mascot } from './mascot/Mascot.tsx';
import { Stage } from './mascot/Stage.tsx';

/**
 * The whole UI is the ball and its gadgets: a full-viewport canvas with the
 * rest-pose mascot on its dark stage. No chrome of any kind.
 */
export default function App() {
  return (
    <div className="stage">
      <Canvas
        shadows
        dpr={[1, 2]}
        camera={{ position: [0, 0.35, 4.6], fov: 38 }}
        gl={{ antialias: true }}
      >
        <Stage />
        <Mascot />
      </Canvas>
    </div>
  );
}
