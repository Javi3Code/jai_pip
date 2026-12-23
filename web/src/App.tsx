import { useCallback, useReducer, useRef } from 'react';
import { Canvas } from '@react-three/fiber';

import { Mascot } from './mascot/Mascot.tsx';
import { Stage } from './mascot/Stage.tsx';
import { canSubmit, initialShellState, shellReducer } from './prompt/shell.ts';
import { submitPrompt } from './prompt/submit.ts';

/**
 * The whole UI is the ball and its gadgets: a full-viewport canvas with the
 * rest-pose mascot on its dark stage. No chrome of any kind. The prompt bar
 * is part of the mascot's surface (the shell, PIP-07 S2/S4): pressing an eye
 * opens the mouth wide and the glassy bar takes the text; it submits to the
 * same-origin `POST /api/prompt` and renders the honest result.
 */
export default function App() {
  const [state, dispatch] = useReducer(shellReducer, initialShellState);
  const stateRef = useRef(state);
  stateRef.current = state;

  const submit = useCallback(() => {
    const s = stateRef.current;
    if (!canSubmit(s) || s.status === 'submitting') return;
    dispatch({ type: 'submit' });
    void submitPrompt(s.draft.trim()).then((result) => {
      dispatch(
        result.ok
          ? { type: 'submitSuccess', response: result.response, exitCode: result.exitCode }
          : { type: 'submitFailure', error: result.error, exitCode: result.exitCode },
      );
    });
  }, []);

  return (
    <div className="stage">
      <Canvas
        shadows
        dpr={[1, 2]}
        camera={{ position: [0, 0.35, 4.6], fov: 38 }}
        gl={{ antialias: true }}
      >
        <Stage />
        <Mascot
          mouthOpen={state.open}
          onEyePress={() => dispatch({ type: 'toggle' })}
        />
      </Canvas>

      {state.open && (
        <div className="prompt-shell">
          <div className="prompt-row">
            <input
              className="prompt-input"
              type="text"
              value={state.draft}
              placeholder="ask PIP…"
              autoFocus
              disabled={state.status === 'submitting'}
              onChange={(e) => dispatch({ type: 'draft', text: e.target.value })}
              onKeyDown={(e) => {
                if (e.key === 'Enter') submit();
              }}
            />
            <button
              className="prompt-send"
              type="button"
              disabled={state.status === 'submitting' || !canSubmit(state)}
              onClick={submit}
            >
              ↵
            </button>
            <button
              className="prompt-close"
              type="button"
              aria-label="close prompt shell"
              onClick={() => dispatch({ type: 'close' })}
            >
              ×
            </button>
          </div>
          {state.status === 'submitting' && (
            <div className="prompt-busy" aria-live="polite">…</div>
          )}
          {state.status === 'done' && state.response !== null && (
            <div className="prompt-response" aria-live="polite">{state.response}</div>
          )}
          {state.status === 'error' && state.error !== null && (
            <div className="prompt-error" aria-live="polite">{state.error}</div>
          )}
        </div>
      )}
    </div>
  );
}
