/**
 * Network wiring for the conversation transcript (T3, S1).
 *
 * Thin client for `GET /api/transcript?session=<id>` plus the desktop-pet
 * bridge variant (the pet page loads over file:// and cannot reach the Go
 * server same-origin; preload.cjs exposes `window.pipPet.transcript` and
 * main.cjs answers it over HTTP from the main process). Both variants share
 * the same normalisation in ./transcript.ts and never fabricate a success:
 * anything that is not a well-formed body or a reachable server is an honest
 * failure naming the route.
 */
import type { PetBridgeResult } from '../prompt/bridge.ts';
import { parseTranscriptResponse, type TranscriptResult } from './transcript.ts';

/** Exit code the transport-failure paths use (the mini loop's code). */
const TRANSPORT_EXIT_CODE = 2;

/** The Electron pet bridge for the transcript (preload.cjs `pipPet.transcript`). */
export type PetTranscriptBridge = (payload: { session: string }) => Promise<PetBridgeResult>;

/** Fetch the recorded conversation for one session (same-origin browser path). */
export async function fetchTranscript(
  session: string,
  fetchImpl: typeof fetch = fetch,
): Promise<TranscriptResult> {
  let res: Response;
  try {
    res = await fetchImpl(`/api/transcript?session=${encodeURIComponent(session)}`);
  } catch (err) {
    const detail = err instanceof Error ? err.message : String(err);
    return {
      ok: false,
      error: `transport failure: could not reach /api/transcript (${detail})`,
      exitCode: TRANSPORT_EXIT_CODE,
    };
  }
  let body: unknown;
  try {
    body = await res.json();
  } catch {
    return {
      ok: false,
      error: `invalid response from /api/transcript (HTTP ${res.status})`,
      exitCode: TRANSPORT_EXIT_CODE,
    };
  }
  return parseTranscriptResponse(body, res.status);
}

/** Fetch the transcript through the Electron pet bridge (desktop pet, S3). */
export async function fetchTranscriptViaBridge(
  session: string,
  bridge: PetTranscriptBridge,
): Promise<TranscriptResult> {
  let result: PetBridgeResult;
  try {
    result = await bridge({ session });
  } catch (err) {
    const detail = err instanceof Error ? err.message : String(err);
    return {
      ok: false,
      error: `transcript bridge failure: ${detail}`,
      exitCode: TRANSPORT_EXIT_CODE,
    };
  }
  if (!result.reached) {
    return {
      ok: false,
      error: `pip serve is not running at ${result.url} — start it with \`pip serve\` (${result.detail})`,
      exitCode: TRANSPORT_EXIT_CODE,
    };
  }
  if (result.body === null) {
    return {
      ok: false,
      error: `invalid response from /api/transcript (HTTP ${result.status})`,
      exitCode: TRANSPORT_EXIT_CODE,
    };
  }
  return parseTranscriptResponse(result.body, result.status);
}
