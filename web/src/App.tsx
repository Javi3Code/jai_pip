import {
  Fragment,
  useCallback,
  useEffect,
  useMemo,
  useReducer,
  useRef,
  useState,
  useSyncExternalStore,
  type CSSProperties,
} from 'react';
import { Canvas, useThree } from '@react-three/fiber';

import { Mascot } from './mascot/Mascot.tsx';
import { Stage } from './mascot/Stage.tsx';
import { EVOLUTION_STAGES, evolutionStageForLevel } from './mascot/evolution.ts';
import type { JuiceKind } from './mascot/juice.ts';
import { NO_PREVIEW_OVERRIDES, parsePreviewQuery } from './mascot/preview.ts';
import { CAMERA, cameraDistanceFor, petCameraDistance } from './mascot/layout.ts';
import { announcementForState, deriveMascotState } from './mascot/state.ts';
import {
  createZampaState,
  startZampa,
  stepZampa,
  zampaBallCentre,
  zampaBallShift,
  zampaMouthPoint,
  zampaPose,
  type ZampaPose,
} from './mascot/zampa.ts';
import { SKINS, skinById } from './mascot/skins.ts';
import { listGadgetConnectors, mountConnectors } from './gadgets/connectors.ts';
import { createCopyGadget } from './gadgets/copy.ts';
import { MODELS_GADGET_ID, createModelsGadget, modelPillLabel } from './gadgets/models.ts';
import { createNewSessionGadget, createSessionsGadget } from './gadgets/sessions.ts';
import { createSkinsGadget, SKINS_GADGET_ID } from './gadgets/skins.ts';
import { ChatLog } from './chat/ChatLog.tsx';
import { StepLedger } from './chat/StepLedger.tsx';
import { fetchTranscript, fetchTranscriptViaBridge, type PetTranscriptBridge } from './chat/client.ts';
import {
  appendInlineError,
  chatReducer,
  chatRows,
  initialChatState,
} from './chat/transcript.ts';
import {
  listModels,
  listModelsViaBridge,
  selectModel as selectModelRequest,
  selectModelViaBridge,
  type PetModelsBridge,
  type PetSelectModelBridge,
} from './models/client.ts';
import { initialModelsState, modelsReducer } from './models/state.ts';
import { canSubmit, initialShellState, shellReducer } from './prompt/shell.ts';
import { submitPrompt, submitPromptViaBridge, type PetPromptBridge } from './prompt/submit.ts';
import { genericPillDescriptor } from './rack/index.ts';
import { listGadgets, pressGadget, registerGadget, subscribe } from './rack/registry.ts';
import {
  PROGRESSION_GADGET_ID,
  createProgressionGadget,
  indicatorView,
} from './progression/indicator.ts';
import { playSfx } from './progression/sfx.ts';
import { ACHIEVEMENT_TABLE } from './progression/achievements.ts';
import { useProgression } from './progression/useProgression.ts';
import { useMeta } from './progression/useMeta.ts';
import {
  discardSession,
  listSessions,
  listSessionsViaBridge,
  statusLabel,
  type PetSessionsBridge,
} from './session/client.ts';
import { sessionStepsFor } from './session/steps.ts';
import { derivePresence } from './surface/presence.ts';
import { mintSessionId } from './session/id.ts';
import { initialSelectorState, selectorReducer } from './session/selector.ts';
import { currentDraft, initialSessionState, sessionReducer } from './session/store.ts';
import { captureReducer, createDeliveryGuard, initialCaptureState } from './stt/capture.ts';
import { deliverWav } from './stt/client.ts';
import { startMicCapture, type MicSession } from './stt/mic.ts';
import { resolveVoiceSession, voiceSessionLink } from './stt/session-link.ts';
import { isSendCommand, resolveVoiceSendText } from './stt/voice-send.ts';
import { encodeWav } from './stt/wav.ts';
import { requestSpeech } from './tts/client.ts';
import { createUtteranceGuard } from './tts/guard.ts';
import { playWav, type WavPlayback } from './tts/player.ts';
import { initialSpeakingState, speakingReducer } from './tts/speaking.ts';
import { rackArc, spokePath, surfaceLayout } from './surface/layout.ts';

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
 * the gadgets registered in ./rack/ (STT, TTS, the copy gadget in
 * ./gadgets/copy.ts and the session gadgets in ./gadgets/sessions.ts)
 * through `useSyncExternalStore`, so future gadgets mount
 * without core changes. The faust-declared gadget connectors (S2/T4,
 * ./gadgets/connectors.ts) join the same contract: fetched from GET
 * /api/gadgets on boot, mounted with namespaced ids through the public SDK,
 * and display-only — a connector press is never a grant or bypass path. The public SDK (./rack/index.ts) is the third-party
 * surface: a gadget with a new, unknown id renders through the GENERIC path
 * below — a generic pill (label, icon glyph with a generic fallback, active
 * indicator, press) — with NO edit to this file. A failing gadget action
 * reports honestly at the rack status surface (`.gadget-status`, S4) — never
 * a fake success, and never a line inside the prompt panel.
 *
 * Sessions (Slice B, B3–B5/B7 + Slice E): the UI holds/adopts the current
 * session id (the pure store in ./session/) and sends it additively with
 * every prompt (`{"prompt","session"}`); the "+" gadget mints and adopts a
 * fresh id, a run that returns a server-minted id (the additive "session"
 * field, E1-b) is adopted so the user can cancel/continue/discard it, and
 * the sessions gadget opens a simplified selector listing the durable
 * sessions (GET /api/sessions) with their state, where a completed session
 * can be continued — the next prompt runs under the same id and the backend
 * preserves the prior conversation (E1-d) — or discarded (its residues
 * deleted). Sessions are independent — switching never mixes context — and
 * each keeps its own draft so typing is never lost when switching.
 *
 * The STT gadget is the HUD callout pill at the upper right — the only STT
 * affordance on the surface, and the headphones (cascos) of S4: it is linked
 * to the session model. Press starts a capture (listening), press again stops
 * it (capturing → delivering); the wav is POSTed to same-origin `POST
 * /api/stt` and the transcript lands in the prompt shell draft AND in the
 * current session's draft — when no session is held the voice input starts a
 * fresh one, so the headphones are tied to getting/creating sessions. A
 * spoken send command («enviar», E1-e) instead SENDS the panel's content —
 * the transcript is the command, not the prompt. A pill session-link
 * indicator and the accessible label reflect the held session.
 * Any failure lands the mascot in `error` with a message naming the failing
 * component — never fake text, never a silent fallback, never a fake session,
 * never a fake send.
 *
 * The TTS gadget is the matching pill at the upper left: pressing it
 * switches speak mode. When on, a prompt response is POSTed to same-origin
 * `POST /api/tts` and the returned wav plays while the `speaking` state
 * drives the mascot (mouth rhythm, relaxed eyes, lit indicator, spoken text
 * in the bar). A failed synthesis is reported honestly in the shell while
 * the response still renders silently — speech is additive, never a gate on
 * the text.
 */
/**
 * Responsive framing camera: positions the app camera at the solved distance
 * for the current viewport and aims it at the world origin — the same lookAt
 * the pure framing math in ./mascot/layout.ts assumes (R3F's default lookAt).
 */
function ResponsiveCamera({ distance }: { distance: number }) {
  const camera = useThree((state) => state.camera);
  const size = useThree((state) => state.size);
  useEffect(() => {
    camera.position.set(0, CAMERA.height, distance);
    camera.lookAt(0, 0, 0);
    camera.updateProjectionMatrix();
  }, [camera, distance, size.width, size.height]);
  return null;
}

/**
 * Desktop-pet quit bridge (electron/preload.cjs): present only in the
 * Electron shell. The pet-mode quit control calls it; main.cjs turns
 * pet:quit into app.quit(), so pressing it closes the pet completely (S2).
 * The browser stage never renders the control, so the bridge is never
 * needed there.
 */
function requestPetQuit(): void {
  const bridge = (window as unknown as { pipPet?: { quit?: () => void } }).pipPet;
  bridge?.quit?.();
}

/**
 * The preload bridge surface (`window.pipPet`, electron/preload.cjs): the
 * prompt, transcript and model requests the pet page routes through the
 * Electron main process because the file:// page cannot reach pip serve
 * same-origin. Optional members: the browser stage has no bridge at all and
 * keeps its same-origin fetches.
 */
type PetBridgeWindow = {
  pipPet?: {
    quit?: () => void;
    prompt?: PetPromptBridge['prompt'];
    transcript?: PetTranscriptBridge;
    models?: PetModelsBridge;
    selectModel?: PetSelectModelBridge;
    sessions?: PetSessionsBridge;
    resize?: (payload: unknown) => Promise<unknown>;
  };
};

/**
 * Read the OS reduced-motion preference synchronously (false without a DOM).
 * Mirrors the mascot's own check so the zampa effect degrades to the honest
 * notice exactly when the 3D motion does.
 */
function prefersReducedMotionMedia(): boolean {
  return (
    typeof window !== 'undefined' &&
    typeof window.matchMedia === 'function' &&
    window.matchMedia('(prefers-reduced-motion: reduce)').matches
  );
}

export default function App() {
  // Deterministic visual-validation overrides from the URL query
  // (`?pip-state=<state>&pip-reduced-motion=1`): parsed once on boot; with no
  // parameters the app behaves exactly as before (off by default).
  const [preview] = useState(() =>
    typeof window === 'undefined'
      ? NO_PREVIEW_OVERRIDES
      : parsePreviewQuery(window.location.search),
  );
  // Responsive framing: the viewport size drives the camera distance so the
  // whole form (body + evolution accessories + ticks + housing + feet) fits
  // inside the safe frame at any window size (./mascot/layout.ts).
  const [viewport, setViewport] = useState(() => ({
    width: typeof window !== 'undefined' ? window.innerWidth : 1280,
    height: typeof window !== 'undefined' ? window.innerHeight : 800,
  }));
  useEffect(() => {
    const onResize = () => {
      // Zampa (S2): while the pet window shrinks around the mouth the layout
      // stays frozen at the base viewport so the mascot does not re-dock in
      // the smaller window; the effect resyncs when it ends.
      if (zampaActiveRef.current) return;
      setViewport({ width: window.innerWidth, height: window.innerHeight });
    };
    window.addEventListener('resize', onResize);
    return () => window.removeEventListener('resize', onResize);
  }, []);
  // Desktop-pet mode: the Electron shell's preload sets `data-desktop-pet`
  // on <html> before modules evaluate (preload.cjs); the browser stage
  // (pip serve) never has it. S1: the pet renders the form at half its
  // on-screen size — the camera doubles its distance; the browser stage
  // keeps the solved distance exactly.
  const desktopPet =
    typeof document !== 'undefined' &&
    document.documentElement.hasAttribute('data-desktop-pet');
  const cameraDistance = useMemo(
    () => (desktopPet ? petCameraDistance(viewport) : cameraDistanceFor(viewport)),
    [viewport, desktopPet],
  );
  /**
   * Desktop-pet prompt bridge (S3): the Electron shell's preload exposes
   * `window.pipPet.prompt`, answered by main.cjs's 'pet:prompt' handler,
   * which POSTs to the configured pip serve base URL (default
   * http://127.0.0.1:8798, env PIP_SERVE_URL) from the main process. The
   * pet page loads over file:// and the Go server sends no CORS header, so
   * the prompt cannot go same-origin like the browser stage's — the bridge
   * is the pet's only route, and it never adds a CORS surface. The browser
   * stage has no bridge and keeps its same-origin path exactly.
   */
  const petPromptBridge = useMemo<PetPromptBridge | undefined>(() => {
    if (!desktopPet) return undefined;
    const bridge = (window as unknown as PetBridgeWindow).pipPet;
    return typeof bridge?.prompt === 'function' ? { prompt: bridge.prompt } : undefined;
  }, [desktopPet]);
  /**
   * Desktop-pet transcript bridge (S1): GET /api/transcript through the
   * Electron main process (preload `pipPet.transcript` → main.cjs
   * 'pet:transcript'). Absent in the browser stage.
   */
  const petTranscriptBridge = useMemo<PetTranscriptBridge | undefined>(() => {
    if (!desktopPet) return undefined;
    const bridge = (window as unknown as PetBridgeWindow).pipPet;
    return typeof bridge?.transcript === 'function' ? bridge.transcript : undefined;
  }, [desktopPet]);
  /**
   * Desktop-pet model bridges (S2): GET /api/models and POST /api/model
   * through the Electron main process (preload `pipPet.models` /
   * `pipPet.selectModel`). Absent in the browser stage.
   */
  const petModelsBridge = useMemo<PetModelsBridge | undefined>(() => {
    if (!desktopPet) return undefined;
    const bridge = (window as unknown as PetBridgeWindow).pipPet;
    return typeof bridge?.models === 'function' ? bridge.models : undefined;
  }, [desktopPet]);
  const petSelectModelBridge = useMemo<PetSelectModelBridge | undefined>(() => {
    if (!desktopPet) return undefined;
    const bridge = (window as unknown as PetBridgeWindow).pipPet;
    return typeof bridge?.selectModel === 'function' ? bridge.selectModel : undefined;
  }, [desktopPet]);
  /**
   * Desktop-pet sessions bridge (wave 6): GET /api/sessions through the
   * Electron main process (preload `pipPet.sessions` → main.cjs
   * 'pet:sessions'), so the additive typed `steps` and `provider` fields
   * reach the pet's step ledger and presence snapshot like the transcript
   * and model calls do. Absent in the browser stage (same-origin fetch).
   */
  const petSessionsBridge = useMemo<PetSessionsBridge | undefined>(() => {
    if (!desktopPet) return undefined;
    const bridge = (window as unknown as PetBridgeWindow).pipPet;
    return typeof bridge?.sessions === 'function' ? bridge.sessions : undefined;
  }, [desktopPet]);
  const [state, dispatch] = useReducer(shellReducer, initialShellState);
  // Eat-the-prompt trigger: incremented on every send so the mascot can run
  // the cosmetic eat animation. The send flow itself never waits on it.
  const [eatToken, setEatToken] = useState(0);
  // Zampa eating effect (S2): incremented on every send next to the eat
  // token. The pure machine in ./mascot/zampa.ts steps the pet window's size
  // (Electron resize bridge) or the stage's CSS transform scale (browser),
  // draws the ledger into the mouth and restores everything — cosmetic only,
  // never a gate on the send. Reduced motion shows a brief honest indicator.
  const [zampaToken, setZampaToken] = useState(0);
  const zampaTokenRef = useRef(0);
  const zampaActiveRef = useRef(false);
  const stageRef = useRef<HTMLDivElement | null>(null);
  const zampaPoseRef = useRef<ZampaPose | null>(null);
  const [zampaNotice, setZampaNotice] = useState(false);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  // The keyboard affordance that opens/closes the prompt panel (the visor
  // press as a focusable control): Escape restores focus to it.
  const visorRef = useRef<HTMLButtonElement | null>(null);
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
  // The session store: the current session id + per-session drafts (B3/B7).
  const [sessionStore, dispatchSessionStore] = useReducer(sessionReducer, initialSessionState);
  const sessionStoreRef = useRef(sessionStore);
  sessionStoreRef.current = sessionStore;
  // The session selector state (B4/B5): the list, its honest errors and the
  // in-flight discard.
  const [selector, dispatchSelector] = useReducer(selectorReducer, initialSelectorState);
  const selectorRef = useRef(selector);
  selectorRef.current = selector;
  // The conversation log (T3, S1): the whole chat rendering for the prompt
  // panel — populated from GET /api/transcript for the held session and
  // appended from POST /api/prompt's additive `messages` field. The ref
  // remembers which session the log is synced to, so a server-adopted id
  // skips the transcript reload (the just-appended turn already belongs to
  // it) and StrictMode's double effect never double-fetches.
  const [chat, dispatchChat] = useReducer(chatReducer, initialChatState);
  const chatSessionRef = useRef<string | null>(null);
  const chatLogRef = useRef<HTMLDivElement | null>(null);
  // The model selector panel (T4, S2): the live catalogue, the active model
  // and its honest errors; the rack pill shows the effective active id.
  const [models, dispatchModels] = useReducer(modelsReducer, initialModelsState);
  const modelsRef = useRef(models);
  modelsRef.current = models;
  // Progression (Slice C): the persistent XP/level/mood/bond state, loaded
  // honestly from the local save, driven by completed work and care.
  const progression = useProgression();
  const progressionRef = useRef(progression);
  progressionRef.current = progression;
  // Meta (Slice D): the persistent achievements/daily-loop/skins state, in
  // its own save (pip-meta). The two award sites record through it with the
  // core's honest outcome — never fabricated progression.
  const meta = useMeta();
  const metaRef = useRef(meta);
  metaRef.current = meta;
  // The progression detail popover (bond / mood / form / save honesty).
  const [progressOpen, setProgressOpen] = useState(false);
  // Juice trigger (C4): a kind plus an incremented token, the same pattern
  // as the eat token — the mascot steps the pure burst machine on it.
  const [juice, setJuice] = useState<{ kind: JuiceKind; token: number } | null>(null);
  const juiceTokenRef = useRef(0);
  /**
   * Fire a juice burst (C4) and its sound. The sound is honest: `playSfx`
   * returns whether it actually played and the UI never claims otherwise —
   * the visual juice carries the feedback on its own.
   */
  const fireJuice = useCallback((kind: JuiceKind) => {
    juiceTokenRef.current += 1;
    setJuice({ kind, token: juiceTokenRef.current });
    playSfx(kind);
  }, []);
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

  /**
   * Refresh the session list from GET /api/sessions. The honest result is
   * recorded in the selector state: the list on success (empty when the
   * store is disabled — never a fabricated one), the named error on failure.
   */
  const refreshSessions = useCallback(async () => {
    const result =
      petSessionsBridge !== undefined
        ? await listSessionsViaBridge(petSessionsBridge)
        : await listSessions();
    if (result.ok) {
      dispatchSelector({ type: 'listLoaded', sessions: result.sessions });
    } else {
      dispatchSelector({ type: 'listFailed', error: result.error });
    }
  }, [petSessionsBridge]);

  /**
   * Adopt a freshly minted id (the "+" gadget): the new session becomes
   * current and the shell loads its (empty) draft — the previous session's
   * draft is kept by the store, contexts never mix.
   */
  const adoptNewSession = useCallback((id: string) => {
    const next = sessionReducer(sessionStoreRef.current, { type: 'newSession', id });
    dispatchSessionStore({ type: 'newSession', id });
    dispatch({ type: 'draft', text: currentDraft(next) });
  }, []);

  /**
   * Continue a session from the selector (B5/E1-d): adopt its id as current
   * so the next prompt runs under it — the backend's continue preserves the
   * prior conversation (a fresh run under the same id with the real prior
   * conversation as delimited context, b4feab0) — load its draft and close
   * the selector.
   */
  const continueSession = useCallback((id: string) => {
    const next = sessionReducer(sessionStoreRef.current, { type: 'adoptSession', id });
    dispatchSessionStore({ type: 'adoptSession', id });
    dispatch({ type: 'draft', text: currentDraft(next) });
    dispatchSelector({ type: 'close' });
  }, []);

  /**
   * Discard a session from the selector (B5): POST /api/sessions/discard
   * deletes its residues; on success the session leaves the list and, if it
   * was the current one, the store falls back to no session. Any refusal
   * (409 still running, 404 unknown, 400 invalid) is surfaced honestly.
   */
  const handleDiscard = useCallback(
    (id: string) => {
      dispatchSelector({ type: 'discardStarted', id });
      void discardSession(id).then((result) => {
        if (!result.ok) {
          dispatchSelector({ type: 'discardFailed', id, error: result.error });
          return;
        }
        dispatchSelector({ type: 'discardSucceeded', id });
        const before = sessionStoreRef.current;
        const next = sessionReducer(before, { type: 'discardSession', id });
        dispatchSessionStore({ type: 'discardSession', id });
        // The discarded session was current: the shell loads the draft of
        // whatever the store now holds (the no-session draft).
        if (next.currentId !== before.currentId) {
          dispatch({ type: 'draft', text: currentDraft(next) });
        }
        void refreshSessions();
      });
    },
    [refreshSessions],
  );

  /**
   * The sessions gadget press: toggle the selector. Opening starts a fresh
   * list fetch; closing returns to rest.
   */
  const handleOpenSelector = useCallback(() => {
    if (selectorRef.current.open) {
      dispatchSelector({ type: 'close' });
      return;
    }
    dispatchSelector({ type: 'open' });
    void refreshSessions();
  }, [refreshSessions]);

  /**
   * Refresh the model catalogue from GET /api/models (T4, S2). The honest
   * result is recorded in the model panel state: the chat-capable list and
   * the effective active id on success, the named catalogue error on failure
   * (rendered in the panel instead of an empty list — never a fake list).
   */
  const refreshModels = useCallback(async () => {
    const result =
      petModelsBridge !== undefined ? await listModelsViaBridge(petModelsBridge) : await listModels();
    if (result.ok) {
      dispatchModels({ type: 'listLoaded', models: result.models, active: result.active });
    } else {
      dispatchModels({ type: 'listFailed', error: result.error });
    }
  }, [petModelsBridge]);

  /**
   * The model gadget press: toggle the panel. Opening starts a fresh
   * catalogue fetch; closing returns to rest (the pill keeps the last
   * honest active id).
   */
  const handleOpenModelPanel = useCallback(() => {
    if (modelsRef.current.open) {
      dispatchModels({ type: 'close' });
      return;
    }
    dispatchModels({ type: 'open' });
    void refreshModels();
  }, [refreshModels]);

  /**
   * Select a model from the panel (T4, S2): POST /api/model. The success
   * marks the returned active id; any refusal (400 unknown/not chat-capable,
   * 502 catalogue unreadable, transport) is recorded honestly in the panel
   * and never changes the active mark.
   */
  const handleSelectModel = useCallback(
    (id: string) => {
      dispatchModels({ type: 'selectStarted', id });
      const send =
        petSelectModelBridge !== undefined
          ? selectModelViaBridge(id, petSelectModelBridge)
          : selectModelRequest(id);
      void send.then((result) => {
        if (result.ok) {
          dispatchModels({ type: 'selectSucceeded', id, active: result.active });
        } else {
          dispatchModels({ type: 'selectFailed', id, error: result.error });
        }
      });
    },
    [petSelectModelBridge],
  );

  /**
   * A body tap on the mascot is a pet (the care interaction, C2/C6): the
   * mood lifts to love, the bond grows, and the care juice burst lands.
   * The meta layer (D2) records the care award with the core's honest
   * outcome — quest progress, streak and badges derive from it.
   */
  const handlePet = useCallback(() => {
    const outcome = progressionRef.current.care();
    metaRef.current.recordCare(outcome.state, outcome);
    fireJuice('care');
  }, [fireJuice]);

  /**
   * Eye press: open the prompt panel (loading the current session's draft
   * into the shell) or close it back to rest.
   */
  const handleTogglePanel = useCallback(() => {
    const wasOpen = stateRef.current.open;
    dispatch({ type: 'toggle' });
    if (!wasOpen) {
      // Opening: the shell starts from rest, so the current session's draft
      // is loaded into it (B7: typing is never lost when switching).
      dispatch({ type: 'draft', text: currentDraft(sessionStoreRef.current) });
    }
  }, []);

  /**
   * The send core, shared by the panel submit and the voice send command
   * (E1-e) so both paths behave identically: the cosmetic eat animation,
   * the POST with the held session id, and the honest result handling —
   * including the E1-b adoption of the server's session id when the UI held
   * none and the run returned one (a real returned id only, never
   * fabricated; the store's guard refuses anything invalid).
   */
  const runSend = useCallback(
    (text: string) => {
      // Cosmetic: the ball eats the prompt it just sent — the eat animation
      // plus the zampa effect (window shrink toward the mouth, exaggerated
      // mouth, ledger swallowed). The POST below and its honest result are
      // unaffected by the animations.
      setEatToken((t) => t + 1);
      setZampaToken((t) => t + 1);
      // The held session id travels additively with the prompt; without one
      // the body is exactly the original {prompt} and the server mints a
      // fresh session and returns its id.
      const session = sessionStoreRef.current.currentId ?? undefined;
      // Desktop pet (S3): the prompt reaches pip serve through the
      // Electron main-process bridge; the browser stage keeps the
      // same-origin POST exactly as before.
      const send =
        petPromptBridge !== undefined
          ? submitPromptViaBridge(text, session, petPromptBridge)
          : submitPrompt(text, session);
      void send.then((result) => {
        dispatch(
          result.ok
            ? { type: 'submitSuccess', response: result.response, exitCode: result.exitCode }
            : result.offline
              ? // No pip serve was listening (S3): the honest offline
                // message renders and the mascot keeps its rest face — the
                // error face belongs to a failure the server really
                // answered with, never to an absent server.
                { type: 'serverUnavailable', error: result.error }
              : { type: 'submitFailure', error: result.error, exitCode: result.exitCode },
        );
        // T3/S1: append the turn to the chat log — from the additive
        // `messages` field when the server returned it, falling back to the
        // existing `response` string (the reducer owns that choice).
        if (result.ok) {
          dispatchChat({
            type: 'promptSucceeded',
            prompt: text,
            response: result.response,
            messages: result.messages,
            cards: result.cards,
            session: result.session,
          });
        }
        // E1-b: adopt the run's session id when the UI held none and the
        // server returned one (the additive "session" field — the
        // client-supplied id echoed back, or the server-minted id). The sent
        // prompt travels with it as the session's draft, so the user can
        // cancel/continue/discard the run's session.
        if (
          result.ok &&
          result.session !== undefined &&
          sessionStoreRef.current.currentId !== result.session
        ) {
          // The appended turn already belongs to the adopted id: sync the
          // chat to it without a transcript reload.
          chatSessionRef.current = result.session;
          dispatchSessionStore({ type: 'adoptServerSession', id: result.session, draft: text });
        }
        // The run just registered/updated a session record: refresh the list
        // so the sessions count stays honest (an honest empty list when the
        // store is disabled — never a fabricated one).
        void refreshSessions();
        // Completed work feeds the progression (C1/C8): the real XP award
        // lands in the save, and the juice burst celebrates it — a level-up
        // gets the big burst, a plain run the small one. Never fabricated:
        // the outcome is the core's honest report. The meta layer (D2) also
        // records the award — quest progress, streak and badges derive from
        // the same honest outcome.
        if (result.ok) {
          const outcome = progressionRef.current.completedWork();
          metaRef.current.recordWork(outcome.state, outcome);
          fireJuice(outcome.leveledUp ? 'levelUp' : 'xpGain');
        }
        // Speak mode on: the response is spoken after it renders. An
        // empty response has nothing to say and stays silent.
        if (result.ok && ttsRef.current.mode === 'on' && result.response.trim().length > 0) {
          void speak(result.response);
        }
      });
    },
    [speak, refreshSessions, fireJuice, petPromptBridge],
  );

  const submit = useCallback(() => {
    const s = stateRef.current;
    if (!canSubmit(s) || s.status === 'submitting') return;
    dispatch({ type: 'submit' });
    runSend(s.draft.trim());
  }, [runSend]);

  /**
   * Voice send command (E1-e): the spoken «enviar» sends the panel's content
   * instead of just landing the transcript. The panel opens with the prompt
   * as the draft, the session store keeps the same draft, and the submit
   * lifecycle starts; a submit already in flight is never sent twice (the
   * caller checks before dispatching).
   */
  const voiceSend = useCallback(
    (text: string) => {
      dispatchSessionStore({ type: 'draft', text });
      dispatch({ type: 'voiceSend', text });
      runSend(text);
    },
    [runSend],
  );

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
              // Voice send command (E1-e, product decision 2026-12-26): the
              // transcript lands in the panel (not auto-send), BUT a spoken
              // send command («enviar») SENDS the panel's content instead of
              // just landing it. Nothing to send is an honest failure —
              // never a fake send; a submit in flight is never sent twice.
              if (isSendCommand(result.text)) {
                const target = resolveVoiceSendText(
                  stateRef.current.open,
                  stateRef.current.draft,
                  currentDraft(sessionStoreRef.current),
                );
                if (target === null) {
                  failCapture('stt', 'voice send: nothing to send — the prompt panel has no prompt');
                  return;
                }
                if (stateRef.current.status === 'submitting') {
                  failCapture('stt', 'voice send: a prompt is already being submitted');
                  return;
                }
                dispatchCapture({ type: 'success' });
                voiceSend(target);
                return;
              }
              // The headphones are linked to the session model (S4): the
              // transcript lands in the CURRENT session's draft, and when no
              // session is held the voice input starts a fresh one. A
              // resolution failure is honest — never a fake session, never a
              // fabricated transcript.
              const link = resolveVoiceSession(
                sessionStoreRef.current.currentId,
                mintSessionId,
              );
              if (!link.ok) {
                failCapture('stt', link.error);
                return;
              }
              dispatchCapture({ type: 'success' });
              if (link.created) {
                // Voice started a session: adopt the fresh id so the
                // transcript (and the next prompt) belong to it.
                dispatchSessionStore({ type: 'newSession', id: link.sessionId });
              }
              // The transcript lands in the shell draft; an empty transcript
              // still opens the shell (the bridge stays honest). The session
              // store keeps the same draft under the current session so
              // switching sessions never loses it.
              dispatch({ type: 'sttDelivered', text: result.text });
              dispatchSessionStore({ type: 'draft', text: result.text });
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
  }, [failCapture, voiceSend]);

  // After a submit settles, focus returns to the panel textarea so the next
  // prompt can be typed without reaching for the mouse. An honest offline
  // attempt (S3) refocuses too: the draft survived and the retry is one
  // press away.
  useEffect(() => {
    if (state.status === 'done' || state.status === 'error' || state.status === 'unavailable') {
      textareaRef.current?.focus();
    }
  }, [state.status]);

  // When the panel opens (visor press, keyboard or preview), the prompt input
  // receives focus so typing starts immediately.
  useEffect(() => {
    if (state.open) textareaRef.current?.focus();
  }, [state.open]);

  /** Closing the shell returns to rest: cancel any live capture. */
  const handleClose = useCallback(() => {
    // Invalidate any in-flight STT delivery so a late result cannot re-open
    // the shell the user just closed.
    deliveryRef.current.invalidate();
    dispatch({ type: 'close' });
    if (captureRef.current.status !== 'idle') {
      // The honest capture guard (./stt/mic.ts) rejects when a live capture
      // delivered pure digital silence; on the close path there is no UI to
      // report to — the guard already surfaced that failure on the normal
      // stop path — so the cleanup rejection is swallowed: cleanup only,
      // never a state change and never unhandled-rejection console noise.
      void micRef.current?.stop().catch(() => {});
      micRef.current = null;
      dispatchCapture({ type: 'reset' });
    }
    // Keyboard focus returns to the visor control that opened the panel.
    visorRef.current?.focus();
  }, []);

  // Escape closes the open prompt panel from anywhere and restores focus
  // (handleClose). The session selector's own Escape stops propagation so it
  // closes alone when it is the top panel.
  useEffect(() => {
    if (!state.open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      e.preventDefault();
      handleClose();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [state.open, handleClose]);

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
   * reports honestly at the rack status surface (S4) — never silently.
   */
  const handleGadgetPress = useCallback((id: string) => {
    void pressGadget(id).catch((err: unknown) => {
      const detail = err instanceof Error ? err.message : String(err);
      dispatch({ type: 'gadgetFailed', error: `gadget ${id}: ${detail}` });
    });
  }, []);

  // Mount the gadgets through the slot contract: STT, TTS, the copy gadget
  // and the session gadgets register on free slots; the cleanup unregisters
  // them, so a remount (StrictMode) re-registers cleanly.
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
      registerGadget(
        createNewSessionGadget({
          mintId: mintSessionId,
          adopt: adoptNewSession,
          reportFailure: (error) => dispatch({ type: 'gadgetFailed', error }),
        }),
      ),
      registerGadget(
        createSessionsGadget({
          openSelector: handleOpenSelector,
          reportFailure: (error) => dispatch({ type: 'gadgetFailed', error }),
        }),
      ),
      registerGadget(
        createProgressionGadget({
          toggleDetails: () => setProgressOpen((open) => !open),
          reportFailure: (error) => dispatch({ type: 'gadgetFailed', error }),
        }),
      ),
      registerGadget(
        createSkinsGadget({
          getSelection: () => ({
            selected: metaRef.current.state.selectedSkin,
            unlocked: metaRef.current.state.unlockedSkins,
          }),
          getOrder: () => SKINS.ids,
          select: (id) => metaRef.current.selectSkin(id),
          reportFailure: (error) => dispatch({ type: 'gadgetFailed', error }),
        }),
      ),
      registerGadget(
        createModelsGadget({
          openPanel: handleOpenModelPanel,
          reportFailure: (error) => dispatch({ type: 'gadgetFailed', error }),
        }),
      ),
    ];
    return () => {
      for (const unregister of unregisters) unregister();
    };
  }, [handleSttPress, handleTtsToggle, adoptNewSession, handleOpenSelector, handleOpenModelPanel]);

  // First mount: fetch the session list once so the sessions count badge is
  // honest from the start (an honest empty list when the store is disabled).
  useEffect(() => {
    void refreshSessions();
  }, [refreshSessions]);

  // First mount: fetch the model catalogue once so the rack pill names the
  // effective active model from the start (catalogue failure stays honest
  // inside the panel; the pill falls back to "default", never a fake id).
  useEffect(() => {
    void refreshModels();
  }, [refreshModels]);

  // T3/S1: populate the conversation log from GET /api/transcript whenever
  // the held session changes. A session the chat is already synced to (a
  // server-adopted id whose turn just appended) is skipped; a result for a
  // session that is no longer current is dropped by the reducer.
  useEffect(() => {
    const sessionId = sessionStore.currentId;
    if (chatSessionRef.current === sessionId) return;
    chatSessionRef.current = sessionId;
    dispatchChat({ type: 'syncSession', sessionId });
    if (sessionId === null) return;
    const load =
      petTranscriptBridge !== undefined
        ? fetchTranscriptViaBridge(sessionId, petTranscriptBridge)
        : fetchTranscript(sessionId);
    void load.then((result) => {
      if (result.ok) {
        dispatchChat({
          type: 'transcriptLoaded',
          sessionId,
          messages: result.messages,
          cards: result.cards,
        });
      } else {
        dispatchChat({ type: 'transcriptFailed', sessionId, error: result.error });
      }
    });
  }, [sessionStore.currentId, petTranscriptBridge]);

  // T3/S1: the chat log scrolls on its own and follows the newest message.
  // Wave 2: it also re-follows when the radial model panel opens and the pet
  // ledger yields room, so the newest turn is never left clipped.
  useEffect(() => {
    const el = chatLogRef.current;
    if (el !== null) el.scrollTop = el.scrollHeight;
  }, [chat, state.status, state.open, models.open]);

  // Faust-declared gadget connectors (S2/T4): fetch GET /api/gadgets on boot
  // and mount the returned connectors through the public rack SDK — namespaced
  // ids ("faust:<dock id>"), so they can never collide with the base rack's
  // own slots and render through the generic pill path with NO core edit. The
  // cleanup unregisters them, so a remount (StrictMode) re-registers cleanly.
  // The fetch is honest end to end: a bare manifest (empty list) mounts
  // nothing and is never an error; a fetch failure reports through the
  // gadgetFailed channel and mounts nothing — the base rack is never broken.
  // A connector press is display only (./gadgets/connectors.ts): never a
  // grant or bypass path, never any request.
  useEffect(() => {
    let cancelled = false;
    const unregisters: Array<() => void> = [];
    void listGadgetConnectors().then((result) => {
      if (cancelled) return;
      const mounts = mountConnectors(result, (error) =>
        dispatch({ type: 'gadgetFailed', error }),
      );
      for (const mount of mounts) {
        unregisters.push(registerGadget(mount));
      }
    });
    return () => {
      cancelled = true;
      for (const unregister of unregisters) unregister();
    };
  }, []);

  // The named mascot state (design/pip-mascot.md, state table): derived from
  // the real runtime signals — never invented — and overridable only by the
  // explicit visual-validation query parameter. A session the server reports
  // as `running` is work in flight, so it feeds `focused` like a submit does.
  const currentSessionRunning =
    sessionStore.currentId !== null &&
    selector.sessions.some(
      (session) => session.id === sessionStore.currentId && session.status === 'running',
    );
  const liveMascotState = deriveMascotState({
    panelOpen: state.open,
    working: state.status === 'submitting' || currentSessionRunning,
    failing: state.status === 'error' || capture.status === 'error',
    listening: capture.status === 'listening',
    speaking: tts.phase === 'speaking',
  });
  const mascotState = preview.state ?? liveMascotState;

  // Wave 6 presence snapshot (S3): the active session's real provider and
  // typed step ledger (GET /api/sessions) plus the model panel's effective
  // active id — the ledger head states what PIP is doing right now, never a
  // decorative label. Missing data degrades to honest fallbacks.
  const activeSession =
    sessionStore.currentId !== null
      ? (selector.sessions.find((session) => session.id === sessionStore.currentId) ?? null)
      : null;
  const activeSteps = sessionStepsFor(selector.sessions, sessionStore.currentId);
  const presence = derivePresence({
    mascotState,
    provider: activeSession?.provider ?? null,
    activeModel: models.active,
    steps: activeSteps,
  });

  // Visual validation of the catalogue: `?pip-skin=<id>` and
  // `?pip-evolution=<stage>` override the rendered skin/form (already
  // validated against the real tables by parsePreviewQuery; unknown -> null).
  const previewSkin = preview.skin !== null ? skinById(preview.skin) : null;
  const previewEvolution =
    preview.evolution !== null
      ? (EVOLUTION_STAGES.find((stage) => stage.id === preview.evolution) ?? null)
      : null;
  const previewActive =
    preview.state !== null ||
    preview.reducedMotion !== null ||
    preview.skin !== null ||
    preview.evolution !== null;

  // Visual validation: `?pip-state=prompt-open` also opens the prompt panel so
  // the prompt-open screenshot shows the real panel beside the ball.
  useEffect(() => {
    if (preview.state !== 'prompt-open') return;
    dispatch({ type: 'open' });
    dispatch({ type: 'draft', text: currentDraft(sessionStoreRef.current) });
  }, [preview.state]);

  // Visual validation: `?pip-reduced-motion=1|0` mirrors the override onto
  // the document so the CSS affordances respect it too (the media query
  // remains the default when no override is given).
  useEffect(() => {
    if (preview.reducedMotion === null) return;
    document.documentElement.setAttribute(
      'data-pip-reduced-motion',
      preview.reducedMotion ? '1' : '0',
    );
  }, [preview.reducedMotion]);

  // The session-linked state of the headphones (S4/B6): which session the
  // voice input is tied to, surfaced in the pill's accessible label and the
  // session-link indicator.
  const sessionLink = voiceSessionLink(sessionStore.currentId);

  // Visual validation of the speaking/listening states: the preview also
  // presents the matching gadget affordance (TTS speaking pulse / STT
  // listening pill) so the capture shows the complete state. Preview-only —
  // off by default and flagged on the stage root as `data-pip-preview`.
  const previewListening = preview.state === 'listening';
  const previewSpeaking = preview.state === 'speaking';
  const listeningPill = capture.status === 'listening' || previewListening;
  const speakingDots = tts.mode === 'on' || previewSpeaking;
  const speakingPulse = tts.phase === 'speaking' || previewSpeaking;

  const pillClass = [
    'stt-pill',
    listeningPill ? 'stt-pill-listening' : '',
    capture.status === 'capturing' || capture.status === 'delivering' ? 'stt-pill-busy' : '',
    capture.status === 'error' ? 'stt-pill-error' : '',
  ]
    .filter(Boolean)
    .join(' ');

  const ttsClass = [
    'tts-gadget',
    speakingDots ? 'tts-gadget-on' : '',
    speakingPulse ? 'tts-gadget-speaking' : '',
  ]
    .filter(Boolean)
    .join(' ');

  // Wave 2 (odd/tasks/pip-visual-fusion.md, S1–S3): the 02 + 03 fusion
  // geometry — the rack pills arc in the top instrument band around the orb
  // and the model panel opens as a radial spoke from the orb. The pure solve
  // lives in ./surface/layout.ts; the CSS reads `--rack-lift` and the inline
  // panel rect, so the rendered surface tracks the real 520×480 pet frame.
  const rackLifts = useMemo(() => rackArc(gadgets.length), [gadgets.length]);
  const rackStyle = useCallback(
    (index: number): CSSProperties =>
      ({ '--rack-lift': `${rackLifts[index]?.lift ?? 0}px` }) as CSSProperties,
    [rackLifts],
  );
  // The full surface solve: the mascot's form box + clear margin never
  // intersects the instrument band, the ledger or the model panel — at rest
  // and with the panel open, in the 520×480 pet window (mascot docked
  // top-left, panel right, ledger bottom) and in the wide browser view (band
  // + panel in the left rail, ledger in the right rail, orb between them).
  const layout = useMemo(
    () =>
      surfaceLayout({
        viewport,
        desktopPet,
        panel: desktopPet ? { width: 164, height: 134 } : { width: 258, height: 200 },
      }),
    [viewport, desktopPet],
  );
  const stageStyle = useMemo(
    () =>
      ({
        '--pip-shift-x': `${layout.shift.x}px`,
        '--pip-shift-y': `${layout.shift.y}px`,
        '--pip-orb-left': `${layout.formClearBox.left}px`,
        '--pip-orb-top': `${layout.formClearBox.top}px`,
        '--pip-orb-right': `${layout.formClearBox.left + layout.formClearBox.width}px`,
        '--pip-orb-bottom': `${layout.formClearBox.top + layout.formClearBox.height}px`,
      }) as CSSProperties,
    [layout],
  );
  // The band: inline geometry when it docks (pet top band / browser left
  // rail); the narrow browser stack keeps its CSS top-centre docking.
  const bandStyle: CSSProperties | undefined =
    layout.mode === 'stack'
      ? undefined
      : {
          left: layout.band.left,
          top: layout.band.top,
          width: layout.band.width,
          height: layout.band.height,
        };
  // The ledger: pet bottom-docked below the orb's clear box; browser right
  // rail beside the orb; narrow browser stack keeps the CSS bottom dock.
  const ledgerStyle: CSSProperties | undefined =
    layout.mode === 'pet'
      ? {
          top: layout.ledger.top,
          bottom: 'auto',
          left: layout.ledger.left,
          right: viewport.width - layout.ledger.left - layout.ledger.width,
          width: 'auto',
          maxHeight: layout.ledger.maxHeight,
          transform: 'none',
        }
      : layout.mode === 'rails'
        ? {
            top: layout.ledger.top,
            bottom: 'auto',
            left: layout.ledger.left,
            right: 'auto',
            width: layout.ledger.width,
            maxHeight: layout.ledger.maxHeight,
            transform: 'none',
          }
        : undefined;

  // Latest layout/viewport for the zampa driver (the effect below runs once
  // per send and reads these without re-subscribing every frame).
  const layoutRef = useRef(layout);
  layoutRef.current = layout;
  const viewportRef = useRef(viewport);
  viewportRef.current = viewport;

  /**
   * Zampa eating effect driver (S2): on every send, step the pure machine in
   * ./mascot/zampa.ts every animation frame and apply its pose:
   *  - Electron pet window: stepped `pet:resize` calls (begin/step/end) so
   *    the window shrinks in small visible steps ANCHORED ON THE BALL (the
   *    window shrinks about its own centre and the stage, pinned to the base
   *    viewport, drifts the ball toward the window centre via
   *    `zampaBallShift`) so the whole mascot clear box stays inside the
   *    window bounds at every step — never clipped by an edge — and the
   *    restore returns to the exact pre-effect size and position.
   *  - browser stage: the same effect as a CSS transform scale on the stage,
   *    anchored at the ball centre.
   *  - both: `--zampa-front` collapses the front end (the prompt ledger) into
   *    the mouth while the mouth opens exaggeratedly.
   *  - reduced motion: no resize, no scale motion, a brief honest indicator.
   * The DOM is driven imperatively so the 60fps pose never re-renders the
   * canvas; React state changes only for the reduced-motion notice.
   */
  useEffect(() => {
    if (zampaToken === zampaTokenRef.current) return;
    zampaTokenRef.current = zampaToken;
    const reduced = preview.reducedMotion ?? prefersReducedMotionMedia();
    let state = startZampa(createZampaState(), reduced);
    if (state.phase === 'idle') return;

    const baseViewport = viewportRef.current;
    const orb = layoutRef.current.orb;
    const ledger = layoutRef.current.ledger;
    const clearBox = layoutRef.current.formClearBox;
    const mouth = zampaMouthPoint(orb);
    const ledgerCx = ledger.left + ledger.width / 2;
    const ledgerCy = ledger.top + ledger.maxHeight / 2;
    // The window shrinks anchored on the ball: the shrink is centred on the
    // window itself (anchor 0.5, 0.5) and the stage content drifts the ball
    // toward the window centre (`zampaBallShift`), so the clear box stays
    // inside the window bounds at every step. The browser stage scales about
    // the ball centre for the same read.
    const anchor = { x: 0.5, y: 0.5 };
    const ballCentre = zampaBallCentre(clearBox);
    const originX = (ballCentre.x / Math.max(1, baseViewport.width)) * 100;
    const originY = (ballCentre.y / Math.max(1, baseViewport.height)) * 100;
    const bridge = desktopPet ? (window as unknown as PetBridgeWindow).pipPet?.resize : undefined;
    let bridgeOk = typeof bridge === 'function' && !reduced;
    let lastKey = '';
    let lastScale = 1;
    let cancelled = false;
    zampaActiveRef.current = true;
    zampaPoseRef.current = zampaPose(state);
    if (reduced) setZampaNotice(true);

    const sendResize = (payload: unknown) => {
      if (!bridgeOk || typeof bridge !== 'function') return;
      void bridge(payload).catch(() => {
        // No resize handler (or the window went away): drop the window
        // motion and keep the rest of the visual effect honest.
        bridgeOk = false;
      });
    };
    if (bridgeOk && !reduced) sendResize({ phase: 'begin', anchor });

    const clearStageMotion = () => {
      const el = stageRef.current;
      if (!el) return;
      el.style.transform = '';
      el.style.transformOrigin = '';
      el.style.left = '';
      el.style.top = '';
      el.style.right = '';
      el.style.bottom = '';
      el.style.width = '';
      el.style.height = '';
    };

    let raf = 0;
    let last = performance.now();
    const tick = (now: number) => {
      if (cancelled) return;
      const dt = Math.min(0.05, Math.max(0, (now - last) / 1000));
      last = now;
      state = stepZampa(state, dt);
      const pose = zampaPose(state);
      zampaPoseRef.current = pose.active ? pose : null;

      // The front end (the prompt ledger) collapses into the mouth across
      // the shrink and the swallow: a little pull builds during the shrink,
      // the swallow finishes it, and the restore brings it back.
      const front =
        state.phase === 'shrink'
          ? 0.5 * pose.progress * pose.progress
          : state.phase === 'swallow'
            ? 0.5 + 0.5 * pose.swallow
            : state.phase === 'restore'
              ? pose.swallow
              : 0;

      const el = stageRef.current;
      if (el) {
        el.dataset.zampaPhase = state.phase;
        el.dataset.zampaStep = String(pose.step);
        el.dataset.zampaSwallow = pose.swallow.toFixed(3);
        el.dataset.zampaFront = front.toFixed(3);
        if (pose.active) el.dataset.zampaActive = '1';
        else delete el.dataset.zampaActive;
        el.style.setProperty('--zampa-swallow', pose.swallow.toFixed(4));
        el.style.setProperty('--zampa-front', front.toFixed(4));
        el.style.setProperty('--zampa-dx', `${(mouth.x - ledgerCx).toFixed(2)}px`);
        el.style.setProperty('--zampa-dy', `${(mouth.y - ledgerCy).toFixed(2)}px`);
      }

      if (!reduced) {
        // Window resize steps (Electron) — one validated call per step change.
        if (bridgeOk && state.phase !== 'notice') {
          const key = `${state.phase}:${pose.step}`;
          if (key !== lastKey && pose.scale !== lastScale) {
            lastKey = key;
            lastScale = pose.scale;
            sendResize({ phase: 'step', scale: pose.scale });
          }
        }
        // Visual stage motion: CSS transform scale in the browser stage;
        // frozen base viewport + ball drift in the Electron pet window.
        if (el && pose.active) {
          if (!desktopPet) {
            // Browser stage: the whole stage scales about the ball centre.
            if (pose.scale !== 1) {
              el.style.transformOrigin = `${originX.toFixed(3)}% ${originY.toFixed(3)}%`;
              el.style.transform = `scale(${pose.scale})`;
            } else {
              el.style.transform = '';
            }
          } else if (bridgeOk && pose.scale !== 1) {
            // Electron pet window: the window shrinks about its own centre;
            // pin the stage to the base viewport and drift the ball toward
            // the window centre so the clear box is never clipped.
            const shift = zampaBallShift(clearBox, baseViewport, pose.scale);
            el.style.left = '0';
            el.style.top = '0';
            el.style.right = 'auto';
            el.style.bottom = 'auto';
            el.style.width = `${baseViewport.width}px`;
            el.style.height = `${baseViewport.height}px`;
            el.style.transform = `translate(${shift.dx.toFixed(2)}px, ${shift.dy.toFixed(2)}px)`;
          } else {
            // No resize bridge (e.g. an embedding without the preload
            // handler): keep the plain surface layout, never a fake shift.
            clearStageMotion();
          }
        }
        // The front-end collapse only reads when the frame is really moving
        // (a bridge-less embedding keeps the plain surface layout so its
        // measured rects stay honest).
        const motionOn =
          !!el &&
          !reduced &&
          ((!desktopPet) || bridgeOk) &&
          (pose.scale !== 1 || front > 0.001);
        if (el) {
          if (motionOn) el.dataset.zampaMotion = '1';
          else delete el.dataset.zampaMotion;
        }
      }

      if (state.phase === 'done') {
        if (!reduced && bridgeOk) sendResize({ phase: 'end' });
        zampaPoseRef.current = null;
        if (el) {
          delete el.dataset.zampaActive;
          delete el.dataset.zampaPhase;
          delete el.dataset.zampaStep;
          delete el.dataset.zampaSwallow;
          delete el.dataset.zampaFront;
          delete el.dataset.zampaMotion;
          el.style.removeProperty('--zampa-swallow');
          el.style.removeProperty('--zampa-front');
          el.style.removeProperty('--zampa-dx');
          el.style.removeProperty('--zampa-dy');
        }
        clearStageMotion();
        zampaActiveRef.current = false;
        if (reduced) setZampaNotice(false);
        // The pet window expanded back: resync the layout viewport.
        setViewport({ width: window.innerWidth, height: window.innerHeight });
        return;
      }
      raf = requestAnimationFrame(tick);
    };
    raf = requestAnimationFrame(tick);

    return () => {
      cancelled = true;
      cancelAnimationFrame(raf);
      if (zampaActiveRef.current) {
        if (!reduced && bridgeOk) sendResize({ phase: 'end' });
        zampaActiveRef.current = false;
      }
      zampaPoseRef.current = null;
      clearStageMotion();
      if (stageRef.current) delete stageRef.current.dataset.zampaMotion;
      if (reduced) setZampaNotice(false);
    };
  }, [zampaToken, desktopPet, preview.reducedMotion]);

  // T3/S1: the rows the chat renders — the conversation (with its honest
  // transcript-load error) plus the shell's inline error (submit/offline/STT
  // failure), which the old single `.prompt-response`/`.prompt-error` blocks
  // used to render outside the conversation.
  const chatInlineError =
    (state.status === 'error' || state.status === 'unavailable') && state.error !== null
      ? state.error
      : null;
  const visibleChatRows = appendInlineError(chatRows(chat), chatInlineError);

  return (
    <div
      ref={stageRef}
      className="stage"
      data-surface-layout={layout.mode}
      style={stageStyle}
      data-mascot-state={mascotState}
      data-tools={state.open || selector.open || models.open || progressOpen || listeningPill || speakingPulse ||
        capture.status === 'capturing' || capture.status === 'delivering' || capture.status === 'error'
        ? 'open' : 'rest'}
      data-pip-preview={previewActive ? '1' : undefined}
    >
      {/* Accessible state announcement: screen readers get in words what
          data-mascot-state gives automation. The sentence changes only on a
          state transition, so a glance or a physics tick never spams. */}
      <p className="sr-only" role="status" aria-live="polite">
        {announcementForState(mascotState)}
      </p>
      {/* Reduced-motion honest indicator for the zampa effect (S2): instead
          of the window resize and scale motion, a brief legible notice says
          the prompt is being eaten. */}
      {zampaNotice && (
        <div className="zampa-notice" role="status" aria-live="polite">
          Zampa — el prompt se traga sin animación
        </div>
      )}
      {/* Keyboard affordance for the visor press: a transparent focusable
          control over the visor. Pointer events pass through to the canvas
          (press, drag, pet stay untouched); Enter/Space opens or closes the
          prompt panel and the focus ring is the only visible effect. */}
      <button
        ref={visorRef}
        type="button"
        className="visor-control"
        aria-label={state.open ? 'Close prompt panel' : 'Open prompt panel'}
        aria-expanded={state.open}
        aria-controls="prompt-panel"
        onClick={handleTogglePanel}
      />
      {/* Desktop-pet quit control (S2): a small power button on the ball's
          lower body, between the legs — visible without hover (the rest
          state hides the rack, never this), keyboard reachable, and it
          closes the pet completely through the preload's bridge (main.cjs
          turns pet:quit into app.quit()). The browser stage never renders
          it: the gate is the same data-desktop-pet marker Stage.tsx reads. */}
      {desktopPet && (
        <button
          type="button"
          className="pet-quit"
          aria-label="Quit PIP"
          title="Quit PIP"
          onClick={requestPetQuit}
        >
          <svg viewBox="0 0 24 24" width="14" height="14" aria-hidden="true" focusable="false">
            <path
              d="M12 3v9"
              stroke="currentColor"
              strokeWidth="1.8"
              strokeLinecap="round"
              fill="none"
            />
            <path
              d="M18.4 6.6a9 9 0 1 1-12.8 0"
              stroke="currentColor"
              strokeWidth="1.8"
              strokeLinecap="round"
              fill="none"
            />
          </svg>
        </button>
      )}
      {/* Wave 2 (03 orbita radial, S2): the dashed orbit ring around the orb
          and, while the model panel is open, the radial spoke from the orb's
          edge to the panel's edge. Decorative only (aria-hidden, clicks pass
          through) — the same math App.tsx uses to dock the panel. */}
      <svg
        className="orbit-ring"
        viewBox={`0 0 ${viewport.width} ${viewport.height}`}
        preserveAspectRatio="none"
        aria-hidden="true"
        focusable="false"
      >
        <circle
          cx={layout.ring.center.x}
          cy={layout.ring.center.y}
          r={layout.ring.radius}
          className="orbit-ring-circle"
        />
        {models.open && (
          <path className="orbit-spoke" d={spokePath(layout.spoke.from, layout.spoke.to)} />
        )}
      </svg>
      <Canvas
        shadows
        dpr={[1, 2]}
        camera={{ fov: CAMERA.fovDegrees }}
        gl={{ antialias: true }}
        style={
          layout.shift.x !== 0 || layout.shift.y !== 0
            ? { transform: `translate(${layout.shift.x}px, ${layout.shift.y}px)` }
            : undefined
        }
      >
        <ResponsiveCamera distance={cameraDistance} />
        <Stage />
        <Mascot
          state={mascotState}
          reducedMotion={preview.reducedMotion ?? undefined}
          mouthOpen={state.open}
          error={mascotState === 'error'}
          speech={
            tts.phase === 'speaking'
              ? { durationMs: tts.durationMs ?? 0, startedAtMs: tts.startedAtMs ?? 0 }
              : previewSpeaking
                ? { durationMs: 0, startedAtMs: 0, preview: true }
                : null
          }
          eatToken={eatToken}
          zampaRef={zampaPoseRef}
          onEyePress={handleTogglePanel}
          listenLevel={() =>
            capture.status === 'listening' && micRef.current ? micRef.current.level() : 0
          }
          listenPreview={previewListening}
          mood={progression.mood}
          evolution={previewEvolution ?? evolutionStageForLevel(progression.level.level)}
          skin={
            previewSkin ??
            (meta.state.selectedSkin !== null ? skinById(meta.state.selectedSkin) : null)
          }
          juice={juice}
          onPetPress={handlePet}
        />
      </Canvas>

      {/* The rack: one pill per registered gadget, rendered from the slot
          registry — the surface is the mascot and its gadgets only, no
          panel, no legend, no chrome. STT keeps its upper-right callout, TTS
          its upper-left pill; the copy gadget joins the same row at the
          upper middle. */}
      <div className="pet-rack" style={bandStyle}>
      {gadgets.map((gadget, index) => {
        if (gadget.id === 'stt') {
          return (
            <Fragment key={gadget.id}>
              {/* STT pill in the instrument band: 5-bar cyan waveform icon,
                  label, session-link indicator and status dot — the only STT
                  affordance on the surface. */}
              <button
                type="button"
                className={pillClass}
                style={rackStyle(index)}
                aria-label={sessionLink.label}
                aria-pressed={listeningPill}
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
                {/* Session-link indicator (S4/B6): the headphones are tied to
                    the session model — lit cyan when the voice input feeds the
                    current session, dim when none is held (speaking starts
                    one). Static, so prefers-reduced-motion is respected. */}
                <span
                  className={
                    sessionLink.sessionHeld
                      ? 'stt-session-link stt-session-link-on'
                      : 'stt-session-link'
                  }
                  aria-hidden="true"
                  title={sessionLink.label}
                >
                  <svg viewBox="0 0 24 24">
                    <path
                      d="M10.5 13.5a4 4 0 0 0 5.66 0l2.83-2.83a4 4 0 1 0-5.66-5.66l-1.41 1.41"
                      fill="none"
                      stroke="currentColor"
                      strokeWidth="1.8"
                      strokeLinecap="round"
                    />
                    <path
                      d="M13.5 10.5a4 4 0 0 0-5.66 0l-2.83 2.83a4 4 0 1 0 5.66 5.66l1.41-1.41"
                      fill="none"
                      stroke="currentColor"
                      strokeWidth="1.8"
                      strokeLinecap="round"
                    />
                  </svg>
                </span>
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
              style={rackStyle(index)}
              aria-label="TTS mode"
              aria-pressed={speakingDots}
              onClick={() => handleGadgetPress(gadget.id)}
            >
              <svg className="tts-icon" viewBox="0 0 24 24" aria-hidden="true">
                <path d="M4 9.5v5h3.6L12 18.5v-13L7.6 9.5H4z" fill="currentColor" />
                <path
                  d="M15.5 9.2a4 4 0 0 1 0 5.6"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.8"
                  strokeLinecap="round"
                />
                <path
                  d="M18 6.8a7.4 7.4 0 0 1 0 10.4"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.8"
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
              style={rackStyle(index)}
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
                  strokeWidth="1.8"
                />
                <path
                  d="M5 15V6a2 2 0 0 1 2-2h9"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.8"
                  strokeLinecap="round"
                />
              </svg>
              <span className="copy-label">{gadget.label}</span>
              <span className="copy-dot" aria-hidden="true" />
            </button>
          );
        }
        if (gadget.id === 'new-session') {
          return (
            <button
              key={gadget.id}
              type="button"
              className="new-session-gadget"
              style={rackStyle(index)}
              aria-label={gadget.label}
              title={gadget.label}
              onClick={() => handleGadgetPress(gadget.id)}
            >
              <svg viewBox="0 0 24 24" aria-hidden="true">
                <path
                  d="M12 5v14M5 12h14"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.8"
                  strokeLinecap="round"
                />
              </svg>
            </button>
          );
        }
        if (gadget.id === 'sessions') {
          // The count badge shows the last honest list: "…" until a list has
          // landed (never a fabricated count), the length once it has.
          const count = selector.loaded ? String(selector.sessions.length) : '…';
          return (
            <button
              key={gadget.id}
              type="button"
              className="sessions-gadget"
              style={rackStyle(index)}
              aria-label={`Sessions (${count})`}
              aria-expanded={selector.open}
              onClick={() => handleGadgetPress(gadget.id)}
            >
              <svg className="sessions-icon" viewBox="0 0 24 24" aria-hidden="true">
                <path
                  d="M12 3.5 3.5 8 12 12.5 20.5 8 12 3.5z"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.8"
                  strokeLinejoin="round"
                />
                <path
                  d="m3.5 12.5 8.5 4.5 8.5-4.5"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.8"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
                <path
                  d="m3.5 16.5 8.5 4.5 8.5-4.5"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.8"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                  opacity="0.55"
                />
              </svg>
              <span className="sessions-label">{gadget.label}</span>
              <span className="sessions-count">{count}</span>
            </button>
          );
        }
        if (gadget.id === PROGRESSION_GADGET_ID) {
          // The XP/level indicator (C1): the REAL level and the REAL XP-to-
          // next from the core's level progress — never a fabricated number.
          // At the capped level it says MAX instead of pretending there is
          // more to earn. Pressing it opens the honest detail popover.
          const view = indicatorView(progression.level);
          const stage = evolutionStageForLevel(progression.level.level);
          return (
            <Fragment key={gadget.id}>
              <button
                type="button"
                className="progression-gadget"
                style={rackStyle(index)}
                aria-label={view.ariaLabel}
                aria-expanded={progressOpen}
                onClick={() => handleGadgetPress(gadget.id)}
              >
                <svg className="progression-icon" viewBox="0 0 24 24" aria-hidden="true">
                  <path
                    d="M12 2.8l2.6 5.6 6.1.7-4.5 4.2 1.2 6-5.4-3-5.4 3 1.2-6L3.3 9.1l6.1-.7z"
                    fill="none"
                    stroke="currentColor"
                    strokeWidth="1.8"
                    strokeLinejoin="round"
                  />
                </svg>
                <span className="progression-level">{view.levelLabel}</span>
                <span className="progression-bar" aria-hidden="true">
                  <span
                    className="progression-bar-fill"
                    style={{ width: `${Math.round(view.ratio * 100)}%` }}
                  />
                </span>
                <span className="progression-xp">{view.xpLabel}</span>
              </button>
              {/* The progression detail popover: the honest picture behind
                  the indicator — mood, bond tier, evolution form, total XP,
                  the save state, and the meta layer (D): streak, today's
                  quests, unlocked badges and the selected skin. A missing
                  or corrupt save says so; an unavailable storage says the
                  progression is not saved — never a fake "saved". */}
              {progressOpen && (
                <section className="progression-details" aria-label="Progression details">
                  <div className="progression-detail-row">
                    <span className="progression-detail-key">Mood</span>
                    <span className="progression-detail-value">
                      {progression.mood.charAt(0).toUpperCase() + progression.mood.slice(1)}
                    </span>
                  </div>
                  <div className="progression-detail-row">
                    <span className="progression-detail-key">Bond</span>
                    <span className="progression-detail-value">
                      {progression.bond.tierName} · {progression.bond.points}/{progression.bond.max}
                      {progression.bond.toNextTier !== null &&
                        ` · ${progression.bond.toNextTier} to next tier`}
                    </span>
                  </div>
                  <div className="progression-detail-row">
                    <span className="progression-detail-key">Form</span>
                    <span className="progression-detail-value">{stage.name}</span>
                  </div>
                  <div className="progression-detail-row">
                    <span className="progression-detail-key">Total XP</span>
                    <span className="progression-detail-value">
                      {progression.state.progression.xp}
                    </span>
                  </div>
                  {/* The meta layer (Slice D): the REAL daily streak, today's
                      quest progress, the unlocked badges and the selected
                      skin — all from the meta save, never fabricated. */}
                  <div className="progression-detail-row">
                    <span className="progression-detail-key">Streak</span>
                    <span className="progression-detail-value">
                      {meta.state.daily.streak > 0
                        ? `${meta.state.daily.streak} day${meta.state.daily.streak === 1 ? '' : 's'}`
                        : 'no active streak'}
                    </span>
                  </div>
                  <div className="progression-detail-row">
                    <span className="progression-detail-key">Quests</span>
                    <span className="progression-detail-value">
                      {meta.quests.runs}/{meta.quests.runTarget} runs ·{' '}
                      {meta.quests.pets}/{meta.quests.petTarget} pets
                      {meta.quests.allComplete ? ' · complete!' : ''}
                    </span>
                  </div>
                  <div className="progression-detail-row">
                    <span className="progression-detail-key">Badges</span>
                    <span className="progression-detail-value">
                      {meta.state.unlockedAchievements.length === 0
                        ? 'none yet'
                        : ACHIEVEMENT_TABLE.filter((achievement) =>
                            meta.state.unlockedAchievements.includes(achievement.id),
                          )
                          .map((achievement) => achievement.name)
                          .join(' · ')}
                    </span>
                  </div>
                  <div className="progression-detail-row">
                    <span className="progression-detail-key">Skin</span>
                    <span className="progression-detail-value">
                      {meta.state.selectedSkin !== null
                        ? (skinById(meta.state.selectedSkin)?.name ?? meta.state.selectedSkin)
                        : 'none'}
                    </span>
                  </div>
                  <div className="progression-detail-row">
                    <span className="progression-detail-key">Save</span>
                    <span
                      className={
                        progression.persisted
                          ? 'progression-detail-value'
                          : 'progression-detail-value progression-detail-warning'
                      }
                    >
                      {!progression.persisted
                        ? 'not saved — storage unavailable'
                        : progression.load.status === 'fresh' &&
                            progression.load.reason !== 'missing'
                          ? `starting fresh (${progression.load.reason})`
                          : 'saved locally'}
                    </span>
                  </div>
                </section>
              )}
            </Fragment>
          );
        }
        if (gadget.id === MODELS_GADGET_ID) {
          // The model selector gadget (T4, S2): the pill shows the effective
          // active model id (or "default" when the server default decides);
          // pressing it opens the catalogue panel.
          return (
            <button
              key={gadget.id}
              type="button"
              className="models-gadget"
              style={rackStyle(index)}
              aria-label={`Model — active: ${modelPillLabel(models.active)}`}
              aria-expanded={models.open}
              onClick={() => handleGadgetPress(gadget.id)}
            >
              <svg className="models-icon" viewBox="0 0 24 24" aria-hidden="true">
                <rect
                  x="7"
                  y="7"
                  width="10"
                  height="10"
                  rx="2"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.8"
                />
                <path
                  d="M10 4v3M14 4v3M10 17v3M14 17v3M4 10h3M4 14h3M17 10h3M17 14h3"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.8"
                  strokeLinecap="round"
                />
              </svg>
              <span className="models-label">{gadget.label}</span>
              <span className="models-active">{modelPillLabel(models.active)}</span>
            </button>
          );
        }
        if (gadget.id === SKINS_GADGET_ID) {
          // The skins gadget (D3): the swatch shows the SELECTED skin's
          // accent colour and the count is the honest number of unlocked
          // skins. Pressing cycles to the next unlocked skin; with nothing
          // to switch to the press reports an honest failure (the gadget
          // factory) — never a fake switch.
          const selected =
            meta.state.selectedSkin !== null ? skinById(meta.state.selectedSkin) : null;
          return (
            <button
              key={gadget.id}
              type="button"
              className="skins-gadget"
              style={rackStyle(index)}
              aria-label={`Skins — current: ${selected?.name ?? 'none'}; press to switch to the next unlocked skin`}
              onClick={() => handleGadgetPress(gadget.id)}
            >
              <span
                className="skins-swatch"
                aria-hidden="true"
                style={{ background: selected?.palette.accent ?? '#3fd9ff' }}
              />
              <span className="skins-label">{gadget.label}</span>
              <span className="skins-count">{meta.state.unlockedSkins.length}</span>
            </button>
          );
        }
        // Generic path: ANY registered gadget whose id has no specialized
        // branch above renders here — a third-party gadget registered through
        // the public SDK (./rack/index.ts) mounts, renders and presses with
        // NO edit to this file. Label, icon glyph (generic fallback for
        // unknown icon strings), active indicator and the press all come from
        // the mount (the pure descriptor in ./rack/genericPill.ts).
        const pill = genericPillDescriptor(gadget);
        return (
          <button
            key={gadget.id}
            type="button"
            className="generic-gadget"
            style={rackStyle(index)}
            aria-label={pill.ariaLabel}
            aria-pressed={gadget.active !== undefined ? gadget.active : undefined}
            onClick={() => handleGadgetPress(gadget.id)}
          >
            <span className="generic-gadget-icon" aria-hidden="true">
              {pill.glyph}
            </span>
            <span className="generic-gadget-label">{pill.label}</span>
            {pill.active && <span className="generic-gadget-active" aria-hidden="true" />}
          </button>
        );
      })}

      {/* Honest gadget failure (S4): the failing gadget's own status
          region — at the rack surface, never a line inside the prompt
          panel. The message is the gadget's honest report, unchanged;
          role="status" + aria-live announce it to screen readers as the
          existing honest-failure patterns do. */}
      {state.gadgetError !== null && (
        <div className="gadget-status" role="status" aria-live="polite">
          {state.gadgetError}
        </div>
      )}

      </div>

      {/* The session selector (B4/B5): a simplified glassy panel listing the
          durable sessions with their current state. Opened by the sessions
          gadget; a completed session can be continued (adopted as current)
          or discarded (its residues deleted). Every state is honest: the
          loading row, the named list/action errors, and the empty state when
          the store holds no records — never a fabricated list. */}
      {selector.open && (
        <section
          className="session-selector"
          aria-label="Sessions"
          onKeyDown={(e) => {
            if (e.key === 'Escape') {
              e.stopPropagation();
              dispatchSelector({ type: 'close' });
            }
          }}
        >
          <header className="session-selector-head">
            <span className="session-selector-title">Sessions</span>
            <button
              className="session-selector-close"
              type="button"
              aria-label="Close sessions"
              onClick={() => dispatchSelector({ type: 'close' })}
            >
              ×
            </button>
          </header>
          {selector.loading && (
            <div className="session-selector-busy" aria-live="polite">
              Loading sessions…
            </div>
          )}
          {selector.error !== null && (
            <div className="session-selector-error" role="alert">
              {selector.error}
            </div>
          )}
          {selector.actionError !== null && (
            <div className="session-selector-error" role="alert">
              {selector.actionError}
            </div>
          )}
          {!selector.loading && selector.error === null && selector.sessions.length === 0 && (
            <div className="session-selector-empty">
              No sessions yet — press + to start one.
            </div>
          )}
          <ul className="session-selector-list">
            {selector.sessions.map((session) => (
              <li
                key={session.id}
                className={
                  sessionStore.currentId === session.id
                    ? 'session-entry session-entry-current'
                    : 'session-entry'
                }
              >
                <span
                  className={`session-state-dot session-state-${session.status}`}
                  aria-hidden="true"
                />
                <div className="session-entry-body">
                  <div className="session-entry-head">
                    <span className="session-entry-id" title={session.id}>
                      {session.id}
                    </span>
                    <span className="session-entry-state">{statusLabel(session.status)}</span>
                    {sessionStore.currentId === session.id && (
                      <span className="session-entry-current-badge">current</span>
                    )}
                  </div>
                  {session.prompt !== undefined && (
                    <div className="session-entry-prompt">{session.prompt}</div>
                  )}
                  <div className="session-entry-meta">
                    {session.lastCompleted >= 0
                      ? `${session.lastCompleted + 1} step${session.lastCompleted === 0 ? '' : 's'} completed`
                      : 'no steps completed'}
                  </div>
                </div>
                {session.status === 'completed' && (
                  <div className="session-entry-actions">
                    <button
                      className="session-action session-action-continue"
                      type="button"
                      title="Continue — the next prompt preserves this conversation"
                      aria-label={`Continue ${session.id} — the next prompt preserves this conversation`}
                      disabled={selector.busyId === session.id}
                      onClick={() => continueSession(session.id)}
                    >
                      Continue
                    </button>
                    <button
                      className="session-action session-action-discard"
                      type="button"
                      disabled={selector.busyId === session.id}
                      onClick={() => handleDiscard(session.id)}
                    >
                      Discard
                    </button>
                  </div>
                )}
              </li>
            ))}
          </ul>
        </section>
      )}

      {/* The model selector panel (T4, S2): the chat-capable models the
          local endpoint really serves (GET /api/models), the active one
          marked, and a press to switch it (POST /api/model). Opened by the
          model gadget on the rack. Every state is honest: the loading row,
          the named catalogue/selection errors (400/502 bodies surfaced
          intact) instead of an empty list, and the empty-catalogue note.
          `active: ""` means the server default decides — no row is marked. */}
      {models.open && (
        <section
          className="model-panel"
          style={{
            left: layout.panel.left,
            top: layout.panel.top,
            width: layout.panel.width,
            height: layout.panel.height,
          }}
          aria-label="Model selector"
          onKeyDown={(e) => {
            if (e.key === 'Escape') {
              e.stopPropagation();
              dispatchModels({ type: 'close' });
            }
          }}
        >
          <header className="model-panel-head">
            <span className="model-panel-title">Model</span>
            <button
              className="model-panel-close"
              type="button"
              aria-label="Close model selector"
              onClick={() => dispatchModels({ type: 'close' })}
            >
              ×
            </button>
          </header>
          {models.loading && (
            <div className="model-panel-busy" aria-live="polite">
              Loading models…
            </div>
          )}
          {models.error !== null && (
            <div className="model-panel-error" role="alert">
              {models.error}
            </div>
          )}
          {models.actionError !== null && (
            <div className="model-panel-error" role="alert">
              {models.actionError}
            </div>
          )}
          {!models.loading && models.error === null && models.loaded && models.models.length === 0 && (
            <div className="model-panel-empty">
              No chat-capable models reported by the endpoint.
            </div>
          )}
          {models.loaded &&
            models.error === null &&
            models.active === '' &&
            models.models.length > 0 && (
              <div className="model-panel-note">
                No model selected — the server default decides.
              </div>
            )}
          <ul className="model-list">
            {models.models.map((model) => {
              const active = model.id === models.active;
              return (
                <li
                  key={model.id}
                  className={active ? 'model-entry model-entry-active' : 'model-entry'}
                >
                  <button
                    type="button"
                    className="model-select"
                    aria-pressed={active}
                    disabled={models.busyId !== null}
                    onClick={() => handleSelectModel(model.id)}
                  >
                    <span className="model-id">{model.id}</span>
                    <span className="model-type">{model.type ?? 'unknown'}</span>
                    {active && <span className="model-active-badge">active</span>}
                  </button>
                </li>
              );
            })}
          </ul>
        </section>
      )}

      {/* The prompt panel beside the ball (design/pip-mascot.md, "Prompt
          panel"): a wide glassy rounded rectangle — deep blue translucent,
          bright cyan glowing border and halo — opened by pressing the visor.
          Left to right: the 4-point sparkle icon, the textarea (Enter sends,
          Shift+Enter newlines) and the cyan send arrow. The ball keeps its
          alive reaction while the panel is open; on send it eats the prompt. */}
      {state.open && (
        <section
          id="prompt-panel"
          className="prompt-panel"
          style={ledgerStyle}
          aria-label="Prompt panel"
        >
          {/* The ledger head (02 cabina de instrumentos): session + local status.
              Hidden in the pet window's compact cap so the empty ledger never
              grows into the ball's feet. */}
          <div className="prompt-head">
            <span className="prompt-head-title">
              {sessionStore.currentId !== null
                ? `Sesión ${sessionStore.currentId} · registro`
                : 'Registro'}
            </span>
            {/* Presence snapshot (S3, wave 6): what PIP is doing right now —
                mascot state, active provider, active model and the current
                real step — bound to the same state the chip, the model panel
                and GET /api/sessions provide. */}
            <span
              className="prompt-head-presence"
              data-presence-state={presence.state}
              data-presence-provider={presence.provider}
              data-presence-model={presence.model}
              data-presence-step={presence.stepState ?? 'none'}
            >
              <span className="presence-item presence-provider" title={`Provider: ${presence.provider}`}>
                {presence.provider}
              </span>
              <span className="presence-item presence-model" title={`Model: ${presence.model}`}>
                {presence.model}
              </span>
              <span
                className={`presence-item presence-step presence-step-${presence.stepState ?? 'none'}`}
                title={presence.step}
              >
                {presence.step}
              </span>
            </span>
            <span className="prompt-head-status">
              {/* Agent state (S3): the ledger states what the dot is doing —
                  the same named state the mascot announces, never invented. */}
              <span className="prompt-head-state" data-mascot-state={mascotState}>
                {mascotState.replace('-', ' ')}
              </span>
              <span className="prompt-live-dot" aria-hidden="true" />local
            </span>
          </div>
          {/* T3/S1: the whole conversation as a chat — user messages,
              markdown assistant replies, structured observation rows and
              inline errors — replacing the single plain-text response blob.
              The log scrolls on its own and follows the newest message.
              Wave 2 (02 cabina): the ledger sits above the prompt row. */}
          {/* Step ledger (S2, wave 6): the active session's typed plan steps
              with their real states — an unexecuted step is pending, never a
              pass. Hidden when the session has no typed steps yet. */}
          <StepLedger steps={activeSteps} />
          {(chat.loading || visibleChatRows.length > 0) && (
            <ChatLog rows={visibleChatRows} loading={chat.loading} logRef={chatLogRef} />
          )}
          {state.status === 'submitting' && (
            <div className="prompt-busy" aria-live="polite">…</div>
          )}
          {state.speechError !== null && (
            <div className="prompt-speech-error" aria-live="polite">{state.speechError}</div>
          )}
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
              rows={2}
              autoFocus
              disabled={state.status === 'submitting'}
              aria-label="Prompt"
              onChange={(e) => {
                const text = e.target.value;
                dispatch({ type: 'draft', text });
                // The session store keeps the same draft under the current
                // session id, so switching sessions never loses it (B7).
                dispatchSessionStore({ type: 'draft', text });
              }}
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
        </section>
      )}
    </div>
  );
}
