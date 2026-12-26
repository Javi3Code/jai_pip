import { Fragment, useCallback, useEffect, useReducer, useRef, useState, useSyncExternalStore } from 'react';
import { Canvas } from '@react-three/fiber';

import { Mascot } from './mascot/Mascot.tsx';
import { Stage } from './mascot/Stage.tsx';
import { createCopyGadget } from './gadgets/copy.ts';
import { canSubmit, initialShellState, shellReducer } from './prompt/shell.ts';
import { submitPrompt } from './prompt/submit.ts';
import { listGadgets, pressGadget, registerGadget, subscribe } from './rack/registry.ts';
import { captureReducer, createDeliveryGuard, initialCaptureState } from './stt/capture.ts';
import { deliverWav } from './stt/client.ts';
import { startMicCapture, type MicSession } from './stt/mic.ts';
import { encodeWav } from './stt/wav.ts';
import { requestSpeech } from './tts/client.ts';
import { createUtteranceGuard } from './tts/guard.ts';
import { playWav, type WavPlayback } from './tts/player.ts';
import { initialSpeakingState, speakingReducer } from './tts/speaking.ts';

/**
 * The whole UI is the ball and its gadgets: a full-viewport canvas with the
 * rest-pose mascot on its dark stage. No chrome of any kind. The prompt
 * entry is the side panel beside the ball (design/pip-mascot.md, "Prompt
 * panel"): pressing the visor/eyes opens it, the eyes widen with excited
 * anticipation and the mouth opens wide as the prompt-open reaction; the
 * text is typed in the panel, not in the mouth. On send the ball EATS the
 * prompt (the pure eat machine in ./mascot/eat.ts, cosmetic only) while the
 * send submits to the same-origin `POST /api/prompt` and renders the honest
 * result.
 *
 * The rack is the slot contract behind the pills: the surface renders exactly
 * the gadgets registered in ./rack/ (STT, TTS and the copy gadget in
 * ./gadgets/copy.ts) through `useSyncExternalStore`, so future gadgets mount
 * without core changes. A failing gadget action reports honestly in the shell
 * (`gadgetError`) — never a fake success.
 *
 * The STT gadget is the HUD callout pill at the upper right — the only STT
 * affordance on the surface. Press starts a capture (listening), press again
 * stops it (capturing → delivering); the wav is POSTed to same-origin
 * `POST /api/stt` and the transcript lands in the prompt shell draft. Any
 * failure lands the mascot in `error` with a message naming the failing
 * component — never fake text, never a silent fallback.
 *
 * The TTS gadget is the matching pill at the upper left: pressing it
 * switches speak mode. When on, a prompt response is POSTed to same-origin
 * `POST /api/tts` and the returned wav plays while the `speaking` state
 * drives the mascot (mouth rhythm, relaxed eyes, lit indicator, spoken text
 * in the bar). A failed synthesis is reported honestly in the shell while
 * the response still renders silently — speech is additive, never a gate on
 * the text.
 */
export default function App() {
  const [state, dispatch] = useReducer(shellReducer, initialShellState);
  // Eat-the-prompt trigger: incremented on every send so the mascot can run
  // the cosmetic eat animation. The send flow itself never waits on it.
  const [eatToken, setEatToken] = useState(0);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const [capture, dispatchCapture] = useReducer(captureReducer, initialCaptureState);
  const stateRef = useRef(state);
  stateRef.current = state;
  const captureRef = useRef(capture);
  captureRef.current = capture;
  const micRef = useRef<MicSession | null>(null);
  // In-flight delivery guard: a result resolving after the shell
  // was closed (or after a new capture started) is ignored, never a reopen.
  const deliveryRef = useRef(createDeliveryGuard());
  // TTS mode + speaking state: the pure machine in ./tts/.
  const [tts, dispatchTts] = useReducer(speakingReducer, initialSpeakingState);
  const ttsRef = useRef(tts);
  ttsRef.current = tts;
  // Live-utterance guard: a new utterance or a toggle off stops all
  // live handles; an orphan can never touch the current one.
  const guardRef = useRef(createUtteranceGuard());
  // The rack: the surface renders exactly the registered
  // gadgets. The registry caches its snapshot, so useSyncExternalStore
  // re-renders only on register/unregister.
  const gadgets = useSyncExternalStore(subscribe, listGadgets);

  /**
   * Speak a response: POST the text to /api/tts, play the wav and drive the
   * `speaking` state for the audio duration. Any failure lands the honest
   * error in the shell while the response keeps rendering silently — never a
   * fake success, never a gate on the text.
   */
  const speak = useCallback(async (text: string) => {
    // A new utterance stops ALL live handles and invalidates the previous
    // generation before any await.
    const token = guardRef.current.begin();

    const result = await requestSpeech(text);
    if (!result.ok) {
      dispatch({ type: 'ttsFailed', error: result.error });
      return;
    }
    // The toggle may have flipped off while the request was in flight.
    if (ttsRef.current.mode !== 'on') return;

    let handle: WavPlayback;
    try {
      handle = await playWav(result.wav, () => {
        // An orphaned utterance (stale token) never ends the current one.
        if (!guardRef.current.isCurrent(token)) return;
        guardRef.current.release(token);
        dispatchTts({ type: 'endSpeaking' });
      });
    } catch (err) {
      const detail = err instanceof Error ? err.message : String(err);
      dispatch({ type: 'ttsFailed', error: detail });
      return;
    }
    // A stale token never adopts: the late handle is stopped here.
    if (!guardRef.current.adopt(token, handle)) {
      handle.stop();
      return;
    }
    if (ttsRef.current.mode !== 'on') {
      handle.stop();
      return;
    }
    dispatchTts({
      type: 'beginSpeaking',
      durationMs: handle.durationMs,
      startedAtMs: performance.now(),
    });
  }, []);

  const submit = useCallback(() => {
    const s = stateRef.current;
    if (!canSubmit(s) || s.status === 'submitting') return;
    dispatch({ type: 'submit' });
    // Cosmetic: the ball eats the prompt it just sent. The POST below and
    // its honest result are unaffected by the animation.
    setEatToken((t) => t + 1);
    void submitPrompt(s.draft.trim()).then((result) => {
      dispatch(
        result.ok
          ? { type: 'submitSuccess', response: result.response, exitCode: result.exitCode }
          : { type: 'submitFailure', error: result.error, exitCode: result.exitCode },
      );
      // Speak mode on: the response is spoken after it renders. An
      // empty response has nothing to say and stays silent.
      if (result.ok && ttsRef.current.mode === 'on' && result.response.trim().length > 0) {
        void speak(result.response);
      }
    });
  }, [speak]);

  /** Honest failure: mascot `error` + the shell carries the message. */
  const failCapture = useCallback(
    (component: 'mic' | 'stt', message: string, exitCode = 2) => {
      dispatchCapture({ type: 'failure', component, message });
      dispatch({ type: 'sttFailed', error: message, exitCode });
    },
    [],
  );

  const handleSttPress = useCallback(() => {
    const s = captureRef.current;

    // Pressing the pill again from `error` returns to rest.
    if (s.status === 'error') {
      deliveryRef.current.invalidate();
      dispatchCapture({ type: 'reset' });
      dispatch({ type: 'close' });
      return;
    }

    // First press: start the mic capture.
    if (s.status === 'idle') {
      const delivery = deliveryRef.current.start();
      dispatchCapture({ type: 'press' }); // -> listening
      startMicCapture()
        .then((session) => {
          if (deliveryRef.current.isCurrent(delivery)) {
            micRef.current = session;
          }
        })
        .catch((err: unknown) => {
          if (!deliveryRef.current.isCurrent(delivery)) return;
          const detail = err instanceof Error ? err.message : String(err);
          failCapture('mic', `microphone unavailable: ${detail}`);
        });
      return;
    }

    // Second press: stop the mic, encode, deliver.
    if (s.status === 'listening') {
      const session = micRef.current;
      if (!session) {
        failCapture('mic', 'microphone session was lost before the capture stopped');
        return;
      }
      micRef.current = null;
      const delivery = deliveryRef.current.start();
      dispatchCapture({ type: 'press' }); // -> capturing
      void session
        .stop()
        .then((samples) => {
          if (!deliveryRef.current.isCurrent(delivery)) return;
          const wav = encodeWav(samples, session.sampleRate);
          dispatchCapture({ type: 'deliver' }); // -> delivering
          void deliverWav(wav).then((result) => {
            if (!deliveryRef.current.isCurrent(delivery)) return;
            if (result.ok) {
              dispatchCapture({ type: 'success' });
              // The transcript lands in the shell draft; an empty transcript
              // still opens the shell (the bridge stays honest).
              dispatch({ type: 'sttDelivered', text: result.text });
            } else {
              failCapture('stt', result.error, result.exitCode);
            }
          });
        })
        .catch((err: unknown) => {
          if (!deliveryRef.current.isCurrent(delivery)) return;
          const detail = err instanceof Error ? err.message : String(err);
          failCapture('mic', `microphone capture failed: ${detail}`);
        });
    }
  }, [failCapture]);

  // After a submit settles, focus returns to the panel textarea so the next
  // prompt can be typed without reaching for the mouse.
  useEffect(() => {
    if (state.status === 'done' || state.status === 'error') {
      textareaRef.current?.focus();
    }
  }, [state.status]);

  /** Closing the shell returns to rest: cancel any live capture. */
  const handleClose = useCallback(() => {
    // Invalidate any in-flight STT delivery so a late result cannot re-open
    // the shell the user just closed.
    deliveryRef.current.invalidate();
    dispatch({ type: 'close' });
    if (captureRef.current.status !== 'idle') {
      void micRef.current?.stop();
      micRef.current = null;
      dispatchCapture({ type: 'reset' });
    }
  }, []);

  /**
   * TTS gadget press: switch speak mode. Toggling off
   * while speaking stops the playback and returns the mascot to rest; the
   * next response renders silently.
   */
  const handleTtsToggle = useCallback(() => {
    // Stop all live handles and invalidate the generation.
    guardRef.current.stopAll();
    dispatchTts({ type: 'toggleMode' });
  }, []);

  /**
   * A rack press: dispatch through the slot registry. A gadget that throws
   * reports honestly in the shell — never silently.
   */
  const handleGadgetPress = useCallback((id: string) => {
    void pressGadget(id).catch((err: unknown) => {
      const detail = err instanceof Error ? err.message : String(err);
      dispatch({ type: 'gadgetFailed', error: `gadget ${id}: ${detail}` });
    });
  }, []);

  // Mount the gadgets through the slot contract: STT, TTS and
  // the copy gadget register on free slots; the cleanup unregisters them, so
  // a remount (StrictMode) re-registers cleanly.
  useEffect(() => {
    const unregisters = [
      registerGadget({ id: 'stt', label: 'STT', icon: 'wave', onPress: handleSttPress }),
      registerGadget({ id: 'tts', label: 'TTS', icon: 'speaker', onPress: handleTtsToggle }),
      registerGadget(
        createCopyGadget({
          getLastResponse: () => stateRef.current.response,
          reportFailure: (error) => dispatch({ type: 'gadgetFailed', error }),
          getClipboard: () => navigator.clipboard ?? null,
        }),
      ),
    ];
    return () => {
      for (const unregister of unregisters) unregister();
    };
  }, [handleSttPress, handleTtsToggle]);

  const pillClass = [
    'stt-pill',
    capture.status === 'listening' ? 'stt-pill-listening' : '',
    capture.status === 'capturing' || capture.status === 'delivering' ? 'stt-pill-busy' : '',
    capture.status === 'error' ? 'stt-pill-error' : '',
  ]
    .filter(Boolean)
    .join(' ');

  const ttsClass = [
    'tts-gadget',
    tts.mode === 'on' ? 'tts-gadget-on' : '',
    tts.phase === 'speaking' ? 'tts-gadget-speaking' : '',
  ]
    .filter(Boolean)
    .join(' ');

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
          error={capture.status === 'error'}
          speech={
            tts.phase === 'speaking'
              ? { durationMs: tts.durationMs ?? 0, startedAtMs: tts.startedAtMs ?? 0 }
              : null
          }
          eatToken={eatToken}
          onEyePress={() => dispatch({ type: 'toggle' })}
        />
      </Canvas>

      {/* The rack: one pill per registered gadget, rendered from the slot
          registry — the surface is the mascot and its gadgets only, no
          panel, no legend, no chrome. STT keeps its upper-right callout, TTS
          its upper-left pill; the copy gadget joins the same row at the
          upper middle. */}
      {gadgets.map((gadget) => {
        if (gadget.id === 'stt') {
          return (
            <Fragment key={gadget.id}>
              {/* Thin curved cyan leader line to the right ear cup (SVG,
                  fixed overlay) — part of the STT callout visual. */}
              <svg
                className="stt-leader"
                viewBox="0 0 100 100"
                preserveAspectRatio="none"
                aria-hidden="true"
              >
                <path
                  d="M 87 12 C 78 20, 74 38, 67 57"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.5"
                  vectorEffect="non-scaling-stroke"
                />
              </svg>
              {/* STT HUD callout pill (design/pip-mascot.md): floating
                  glassy dark rounded pill with a light blue border at the
                  upper right — 5-bar cyan waveform icon, "STT" label, cyan
                  status dot. It is the only STT affordance on the surface. */}
              <button
                type="button"
                className={pillClass}
                aria-label="STT capture"
                aria-pressed={capture.status === 'listening'}
                onClick={() => handleGadgetPress(gadget.id)}
              >
                <span className="stt-wave" aria-hidden="true">
                  <span />
                  <span />
                  <span />
                  <span />
                  <span />
                </span>
                <span className="stt-label">{gadget.label}</span>
                <span className="stt-dot" aria-hidden="true" />
              </button>
            </Fragment>
          );
        }
        if (gadget.id === 'tts') {
          return (
            <button
              key={gadget.id}
              type="button"
              className={ttsClass}
              aria-label="TTS mode"
              aria-pressed={tts.mode === 'on'}
              onClick={() => handleGadgetPress(gadget.id)}
            >
              <svg className="tts-icon" viewBox="0 0 24 24" aria-hidden="true">
                <path d="M4 9.5v5h3.6L12 18.5v-13L7.6 9.5H4z" fill="currentColor" />
                <path
                  d="M15.5 9.2a4 4 0 0 1 0 5.6"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.7"
                  strokeLinecap="round"
                />
                <path
                  d="M18 6.8a7.4 7.4 0 0 1 0 10.4"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.7"
                  strokeLinecap="round"
                />
              </svg>
              <span className="tts-label">{gadget.label}</span>
              <span className="tts-dot" aria-hidden="true" />
            </button>
          );
        }
        if (gadget.id === 'copy') {
          return (
            <button
              key={gadget.id}
              type="button"
              className="copy-gadget"
              aria-label="Copy last response"
              onClick={() => handleGadgetPress(gadget.id)}
            >
              <svg className="copy-icon" viewBox="0 0 24 24" aria-hidden="true">
                <rect
                  x="9"
                  y="9"
                  width="11"
                  height="11"
                  rx="2"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.7"
                />
                <path
                  d="M5 15V6a2 2 0 0 1 2-2h9"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.7"
                  strokeLinecap="round"
                />
              </svg>
              <span className="copy-label">{gadget.label}</span>
              <span className="copy-dot" aria-hidden="true" />
            </button>
          );
        }
        return null;
      })}

      {/* The prompt panel beside the ball (design/pip-mascot.md, "Prompt
          panel"): a wide glassy rounded rectangle — deep blue translucent,
          bright cyan glowing border and halo — opened by pressing the visor.
          Left to right: the 4-point sparkle icon, the textarea (Enter sends,
          Shift+Enter newlines) and the cyan send arrow. The ball keeps its
          alive reaction while the panel is open; on send it eats the prompt. */}
      {state.open && (
        <section
          className="prompt-panel"
          aria-label="Prompt panel"
          onKeyDown={(e) => {
            if (e.key === 'Escape') handleClose();
          }}
        >
          <div className="prompt-row">
            <svg className="prompt-sparkle" viewBox="0 0 24 24" aria-hidden="true">
              <path
                d="M12 2.5l2.05 7.45L21.5 12l-7.45 2.05L12 21.5l-2.05-7.45L2.5 12l7.45-2.05z"
                fill="currentColor"
              />
            </svg>
            <textarea
              ref={textareaRef}
              className="prompt-input"
              value={state.draft}
              placeholder="Escribe tu prompt..."
              rows={3}
              autoFocus
              disabled={state.status === 'submitting'}
              aria-label="Prompt"
              onChange={(e) => dispatch({ type: 'draft', text: e.target.value })}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && !e.shiftKey) {
                  e.preventDefault();
                  submit();
                }
              }}
            />
            <button
              className="prompt-send"
              type="button"
              disabled={state.status === 'submitting' || !canSubmit(state)}
              aria-label="Send prompt"
              onClick={submit}
            >
              <svg viewBox="0 0 24 24" aria-hidden="true">
                <path d="M3.4 20.4l17.6-8.4L3.4 3.6l-.01 6.53L15 12 3.39 13.87z" fill="currentColor" />
              </svg>
            </button>
          </div>
          <button
            className="prompt-close"
            type="button"
            aria-label="Close prompt panel"
            onClick={handleClose}
          >
            ×
          </button>
          {state.status === 'submitting' && (
            <div className="prompt-busy" aria-live="polite">…</div>
          )}
          {state.status === 'done' && state.response !== null && (
            <div className="prompt-response" aria-live="polite">{state.response}</div>
          )}
          {state.speechError !== null && (
            <div className="prompt-speech-error" aria-live="polite">{state.speechError}</div>
          )}
          {state.gadgetError !== null && (
            <div className="prompt-gadget-error" aria-live="polite">{state.gadgetError}</div>
          )}
          {state.status === 'error' && state.error !== null && (
            <div className="prompt-error" aria-live="polite">{state.error}</div>
          )}
        </section>
      )}
    </div>
  );
}
