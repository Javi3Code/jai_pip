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
 */

export interface PromptSuccess {
  ok: true;
  response: string;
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
}

export type PromptResult = PromptSuccess | PromptFailure;

/** Exit code the mini loop uses for loop/transport failures. */
const TRANSPORT_EXIT_CODE = 2;

function asNumber(value: unknown, fallback: number): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : fallback;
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

  if (typeof body === 'object' && body !== null) {
    const b = body as Record<string, unknown>;
    if (b.ok === true && typeof b.response === 'string') {
      // The additive "session" field (E1-b) is surfaced only when the server
      // really returned a usable id — a missing/empty/non-string field stays
      // undefined, never fabricated.
      const session = typeof b.session === 'string' && b.session.length > 0 ? b.session : undefined;
      const success: PromptSuccess = { ok: true, response: b.response, exitCode: asNumber(b.exitCode, 0) };
      if (session !== undefined) success.session = session;
      return success;
    }
    if (b.ok === false && typeof b.error === 'string') {
      return { ok: false, error: b.error, exitCode: asNumber(b.exitCode, TRANSPORT_EXIT_CODE) };
    }
  }

  return {
    ok: false,
    error: `unexpected response from /api/prompt (HTTP ${res.status})`,
    exitCode: TRANSPORT_EXIT_CODE,
  };
}
