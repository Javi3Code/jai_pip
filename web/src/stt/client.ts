/**
 * Thin same-origin client for `POST /api/stt` (PIP-08 T1, frozen API
 * contract). Multipart form field `file` (wav bytes); the bridge answers
 * `{"ok": true, "text": "...", "exitCode": 0}` or
 * `{"ok": false, "error": "...", "exitCode": n}`. This helper normalises
 * both shapes and never fabricates a success — anything that is not a
 * well-formed ok:true body becomes an honest failure naming the `stt`
 * component (S4). An empty transcript is a success with `text: ""`.
 */

export interface SttSuccess {
  ok: true;
  text: string;
  exitCode: number;
}

export interface SttFailure {
  ok: false;
  error: string;
  exitCode: number;
}

export type SttResult = SttSuccess | SttFailure;

/** Exit code the bridge uses for failures (frozen contract). */
const FAILURE_EXIT_CODE = 2;

function asNumber(value: unknown, fallback: number): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : fallback;
}

/** POST the encoded wav to /api/stt; resolves to the bridge's honest result. */
export async function deliverWav(wav: Uint8Array): Promise<SttResult> {
  let res: Response;
  try {
    const form = new FormData();
    form.append(
      'file',
      // slice() yields a Uint8Array over a plain ArrayBuffer (a valid BlobPart).
      new Blob([wav.slice()], { type: 'audio/wav' }),
      'capture.wav',
    );
    res = await fetch('/api/stt', { method: 'POST', body: form });
  } catch (err) {
    const detail = err instanceof Error ? err.message : String(err);
    return {
      ok: false,
      error: `stt transport failure: could not reach /api/stt (${detail})`,
      exitCode: FAILURE_EXIT_CODE,
    };
  }

  let body: unknown;
  try {
    body = await res.json();
  } catch {
    return {
      ok: false,
      error: `stt bridge returned an invalid response (HTTP ${res.status})`,
      exitCode: FAILURE_EXIT_CODE,
    };
  }

  if (typeof body === 'object' && body !== null) {
    const b = body as Record<string, unknown>;
    if (b.ok === true && typeof b.text === 'string') {
      return { ok: true, text: b.text, exitCode: asNumber(b.exitCode, 0) };
    }
    if (b.ok === false && typeof b.error === 'string') {
      return { ok: false, error: b.error, exitCode: asNumber(b.exitCode, FAILURE_EXIT_CODE) };
    }
  }

  return {
    ok: false,
    error: `unexpected response from /api/stt (HTTP ${res.status})`,
    exitCode: FAILURE_EXIT_CODE,
  };
}
