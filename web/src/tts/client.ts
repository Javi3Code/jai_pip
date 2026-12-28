/**
 * Thin same-origin client for `POST /api/tts` (frozen API
 * contract). JSON body `{"text": "<string>"}`; on success HTTP 200 with
 * `Content-Type: audio/wav` and the wav bytes as the body, on failure
 * `{"ok": false, "error": "...", "exitCode": n}`. This helper normalises
 * both shapes and never fabricates a success — anything that is not a
 * well-formed 200 audio body becomes an honest failure naming the `tts`
 * component. A 200 is only trusted as audio when its Content-Type declares
 * wav (see `isWavContentType`); otherwise the body is rejected with a named
 * honest error instead of being handed back as bytes. The fetch
 * implementation is injectable for tests; the audio device is never touched
 * here (see ./player.ts).
 */

export interface TtsSuccess {
  ok: true;
  /** The synthesized wav bytes, ready for playback. */
  wav: ArrayBuffer;
  exitCode: number;
}

export interface TtsFailure {
  ok: false;
  /** Honest error message naming the failing component (`tts`). */
  error: string;
  exitCode: number;
}

export type TtsResult = TtsSuccess | TtsFailure;

/** Exit code the bridge uses for synthesis failures (frozen contract). */
const FAILURE_EXIT_CODE = 2;

function asNumber(value: unknown, fallback: number): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : fallback;
}

/**
 * Strict honesty rule for 200 bodies: the bridge sends `Content-Type:
 * audio/wav`, so a 200 is only treated as wav bytes when its Content-Type
 * is exactly the `audio/wav` MIME (media parameters such as `; charset=...`
 * allowed) or its registered alias `audio/x-wav`. A missing Content-Type or
 * any other type (JSON, HTML, …) is rejected — never handed back as audio.
 */
function isWavContentType(contentType: string | null): boolean {
  if (contentType === null) return false;
  const mime = contentType.split(';')[0].trim().toLowerCase();
  return mime === 'audio/wav' || mime === 'audio/x-wav';
}

/** POST the response text to /api/tts; resolves to the honest result. */
export async function requestSpeech(
  text: string,
  fetchImpl: typeof fetch = fetch,
): Promise<TtsResult> {
  let res: Response;
  try {
    res = await fetchImpl('/api/tts', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ text }),
    });
  } catch (err) {
    const detail = err instanceof Error ? err.message : String(err);
    return {
      ok: false,
      error: `tts transport failure: could not reach /api/tts (${detail})`,
      exitCode: FAILURE_EXIT_CODE,
    };
  }

  if (!res.ok) {
    // The bridge answers failures with {"ok": false, "error": ...}; surface
    // its message when well-formed, otherwise report the status honestly.
    try {
      const body: unknown = await res.json();
      if (typeof body === 'object' && body !== null) {
        const b = body as Record<string, unknown>;
        if (b.ok === false && typeof b.error === 'string') {
          return {
            ok: false,
            error: `tts synthesis failure: ${b.error}`,
            exitCode: asNumber(b.exitCode, FAILURE_EXIT_CODE),
          };
        }
      }
    } catch {
      // Not JSON: fall through to the generic honest failure below.
    }
    return {
      ok: false,
      error: `tts bridge returned HTTP ${res.status}`,
      exitCode: FAILURE_EXIT_CODE,
    };
  }

  // A 200 that does not declare wav content is not audio: refuse it honestly
  // instead of treating JSON/HTML bytes as a wav stream.
  const contentType = res.headers.get('content-type');
  if (!isWavContentType(contentType)) {
    const declared = contentType === null ? 'no Content-Type' : contentType;
    return {
      ok: false,
      error: `tts bridge returned an unexpected response content type ${JSON.stringify(declared)} (expected audio/wav)`,
      exitCode: FAILURE_EXIT_CODE,
    };
  }

  let wav: ArrayBuffer;
  try {
    wav = await res.arrayBuffer();
  } catch (err) {
    const detail = err instanceof Error ? err.message : String(err);
    return {
      ok: false,
      error: `tts bridge returned an unreadable audio body (${detail})`,
      exitCode: FAILURE_EXIT_CODE,
    };
  }

  // An empty body is never a fake success.
  if (wav.byteLength === 0) {
    return {
      ok: false,
      error: 'tts bridge returned an empty audio body',
      exitCode: FAILURE_EXIT_CODE,
    };
  }

  return { ok: true, wav, exitCode: asNumber(0, 0) };
}