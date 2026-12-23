/**
 * Network wiring for the prompt shell (PIP-07 T1, S3).
 *
 * Thin same-origin client for `POST /api/prompt` with body
 * `{"prompt": "<text>"}`. The server answers
 * `{"ok": true, "response": "...", "exitCode": 0}` on success or
 * `{"ok": false, "error": "...", "exitCode": n}` on failure; this helper
 * normalises both shapes and never fabricates a success — anything that is
 * not a well-formed ok:true body becomes an honest failure (exit code 2,
 * the mini loop's transport-failure code).
 */

export interface PromptSuccess {
  ok: true;
  response: string;
  exitCode: number;
}

export interface PromptFailure {
  ok: false;
  error: string;
  exitCode: number;
}

export type PromptResult = PromptSuccess | PromptFailure;

/** Exit code the mini loop uses for loop/transport failures (S3). */
const TRANSPORT_EXIT_CODE = 2;

function asNumber(value: unknown, fallback: number): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : fallback;
}

/** Submit `prompt` to the agent loop; resolves to the server's honest result. */
export async function submitPrompt(prompt: string): Promise<PromptResult> {
  let res: Response;
  try {
    res = await fetch('/api/prompt', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ prompt }),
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
      return { ok: true, response: b.response, exitCode: asNumber(b.exitCode, 0) };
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
