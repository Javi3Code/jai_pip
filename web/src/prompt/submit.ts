/**
 * Network wiring for the prompt shell.
 *
 * Thin same-origin client for `POST /api/prompt` with body
 * `{"prompt": "<text>"}` plus the additive optional `"session"` field: when
 * the UI holds a session id it is sent as `{"prompt","session"}` so the run
 * registers under that id (Slice B); without one the body is exactly the
 * original `{"prompt"}` and the server mints a fresh session, as before.
 * The server answers
 * `{"ok": true, "response": "...", "session": "<id>", "exitCode": 0}` on
 * success or `{"ok": false, "error": "...", "exitCode": n}` on failure;
 * this helper normalises both shapes and never fabricates a success —
 * anything that is not a well-formed ok:true body becomes an honest failure
 * (exit code 2, the mini loop's transport-failure code).
 *
 * The success shape's additive `"session"` field (E1-b, backend b4feab0)
 * carries the run's session id — the client-supplied id echoed back, or the
 * server-minted id when the request carried none. It is surfaced only when
 * the server really returned a usable one (a non-empty string); a missing or
 * malformed field stays `undefined` — never fabricated. The frozen envelope
 * stays exact: the field is consumed additively, never diverged from.
 *
 * The desktop pet (S3) cannot use the same-origin path: the pet page loads
 * over file:// and `pip serve` sends no CORS header, so a file:// page
 * cannot POST to it directly. The pet's prompt is routed through the
 * Electron main process instead — preload.cjs exposes `window.pipPet.prompt`
 * and main.cjs does the HTTP against the configured pip serve base URL
 * (default http://127.0.0.1:8798, env PIP_SERVE_URL). `submitPromptViaBridge`
 * below is that client: it normalises the same frozen envelope and adds one
 * honest distinction — when nothing was listening at the configured URL,
 * the failure carries `offline: true` and names the URL, so the pet states
 * that plainly instead of showing the error face (which belongs to a
 * failure the server really answered with). The browser stage keeps
 * `submitPrompt` and its exact error texts unchanged.
 */
import type { PetBridgeResult } from './bridge.ts';
import { parseTurnCards, type TurnCard } from '../chat/cards.ts';
import { parseChatMessages, type ChatMessage } from '../chat/transcript.ts';

export interface PromptSuccess {
  ok: true;
  response: string;
  /**
   * The conversation turns this prompt added (additive, T2: user, assistant,
   * observation — same shape as the GET /api/transcript entries). `undefined`
   * when the server returned no well-formed field — never fabricated; the
   * caller falls back to the `response` string.
   */
  messages?: ChatMessage[];
  /**
   * The structured turn cards this prompt produced (additive, wave 6 —
   * odd/tasks/pip-flow-cards.md): the same shape as the `cards` entries of
   * GET /api/transcript. `undefined` when the server returned no well-formed
   * field — never fabricated.
   */
  cards?: TurnCard[];
  /**
   * The run's session id (additive, E1-b): the client-supplied id echoed
   * back, or the server-minted id when the request carried none. `undefined`
   * when the server returned no usable id — never fabricated.
   */
  session?: string;
  exitCode: number;
}

export interface PromptFailure {
  ok: false;
  error: string;
  exitCode: number;
  /**
   * Honest offline marker (S3, desktop pet only): true when the configured
   * pip serve base URL was never reachable — the server never answered.
   * The pet renders this plainly and keeps its rest face; the error face
   * belongs to a failure the server really answered with. Never set by the
   * same-origin browser path.
   */
  offline?: boolean;
}

export type PromptResult = PromptSuccess | PromptFailure;

/** Exit code the mini loop uses for loop/transport failures. */
const TRANSPORT_EXIT_CODE = 2;

/**
 * The Electron-shell prompt bridge (S3): preload.cjs exposes
 * `window.pipPet.prompt`, which main.cjs answers by POSTing the payload to
 * the configured pip serve base URL with Node's http/https from the main
 * process (the file:// page cannot POST same-origin and the server sends no
 * CORS header — no new CORS surface is added to the Go server).
 */
export interface PetPromptBridge {
  prompt(payload: { prompt: string; session?: string }): Promise<PetPromptBridgeResult>;
}

/**
 * One bridge answer: either the server answered (`reached: true` — the HTTP
 * status and the parsed JSON body; `body` is null when the body was not
 * JSON), or the configured base URL was not reachable at all
 * (`reached: false` — the URL and the transport detail, e.g. connection
 * refused). Never a fabricated middle ground.
 */
export type PetPromptBridgeResult = PetBridgeResult;

function asNumber(value: unknown, fallback: number): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : fallback;
}

/**
 * Normalise one parsed `/api/prompt` body against the frozen envelope —
 * shared by the same-origin client and the pet bridge client, so both
 * normalisations stay byte-identical. Anything that is not a well-formed
 * ok:true body becomes an honest failure (exit code 2), never a fake
 * success.
 */
function normalizePromptBody(body: unknown, status: number): PromptResult {
  if (typeof body === 'object' && body !== null) {
    const b = body as Record<string, unknown>;
    if (b.ok === true && typeof b.response === 'string') {
      // The additive "session" field (E1-b) is surfaced only when the server
      // really returned a usable id — a missing/empty/non-string field stays
      // undefined, never fabricated.
      const session = typeof b.session === 'string' && b.session.length > 0 ? b.session : undefined;
      // The additive "messages" field (T2/S1) is surfaced only when the
      // server really returned an array — a missing/malformed field stays
      // undefined so the caller falls back to the `response` string.
      const messages = parseChatMessages(b.messages);
      const cards = parseTurnCards(b.cards);
      const success: PromptSuccess = { ok: true, response: b.response, exitCode: asNumber(b.exitCode, 0) };
      if (messages !== undefined) success.messages = messages;
      if (cards !== undefined) success.cards = cards;
      if (session !== undefined) success.session = session;
      return success;
    }
    if (b.ok === false && typeof b.error === 'string') {
      return { ok: false, error: b.error, exitCode: asNumber(b.exitCode, TRANSPORT_EXIT_CODE) };
    }
  }
  return {
    ok: false,
    error: `unexpected response from /api/prompt (HTTP ${status})`,
    exitCode: TRANSPORT_EXIT_CODE,
  };
}

/**
 * Submit `prompt` to the agent loop; resolves to the server's honest result.
 * When `session` is given (a valid, non-empty id held by the UI), the body
 * carries it additively as `{"prompt","session"}`; the server validates it
 * and refuses a concurrent run on the same id honestly. The fetch
 * implementation is injectable for tests (the tts client pattern); the
 * server is never touched in tests.
 */
export async function submitPrompt(
  prompt: string,
  session?: string,
  fetchImpl: typeof fetch = fetch,
): Promise<PromptResult> {
  const payload: Record<string, unknown> = { prompt };
  if (session !== undefined && session.length > 0) payload.session = session;
  let res: Response;
  try {
    res = await fetchImpl('/api/prompt', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    });
  } catch (err) {
    const detail = err instanceof Error ? err.message : String(err);
    return {
      ok: false,
      error: `transport failure: could not reach /api/prompt (${detail})`,
      exitCode: TRANSPORT_EXIT_CODE,
    };
  }

  let body: unknown;
  try {
    body = await res.json();
  } catch {
    return {
      ok: false,
      error: `invalid response from /api/prompt (HTTP ${res.status})`,
      exitCode: TRANSPORT_EXIT_CODE,
    };
  }

  return normalizePromptBody(body, res.status);
}

/**
 * The desktop pet's prompt client (S3): submits through the Electron main
 * bridge to the configured pip serve base URL instead of the same-origin
 * path the browser stage keeps. The bridge implementation is injectable for
 * tests; the network is never touched in tests. Normalisation of the frozen
 * envelope is shared with the same-origin client (normalizePromptBody). An
 * unreachable base URL is an honest offline failure — it names the URL and
 * carries `offline: true` so the UI can state plainly that `pip serve` is
 * not running, without the error face and without a broken fetch surfacing
 * as a raw transport failure.
 */
export async function submitPromptViaBridge(
  prompt: string,
  session: string | undefined,
  bridge: PetPromptBridge,
): Promise<PromptResult> {
  const payload =
    session !== undefined && session.length > 0 ? { prompt, session } : { prompt };
  let result: PetPromptBridgeResult;
  try {
    result = await bridge.prompt(payload);
  } catch (err) {
    // The bridge itself failed (e.g. no handler): honest failure — but not
    // an offline claim, because a broken bridge is no proof the server is
    // down.
    const detail = err instanceof Error ? err.message : String(err);
    return {
      ok: false,
      error: `prompt bridge failure: ${detail}`,
      exitCode: TRANSPORT_EXIT_CODE,
    };
  }

  if (!result.reached) {
    return {
      ok: false,
      offline: true,
      error: `pip serve is not running at ${result.url} — start it with \`pip serve\` (${result.detail})`,
      exitCode: TRANSPORT_EXIT_CODE,
    };
  }

  if (result.body === null) {
    // The server answered but the body was not JSON — the same honest
    // invalid-response failure the same-origin client reports.
    return {
      ok: false,
      error: `invalid response from /api/prompt (HTTP ${result.status})`,
      exitCode: TRANSPORT_EXIT_CODE,
    };
  }

  return normalizePromptBody(result.body, result.status);
}
