/**
 * Network wiring for the model selector (T4, S2).
 *
 * Thin clients for `GET /api/models` (the chat-capable catalogue the local
 * endpoint really serves, with the effective active id) and `POST /api/model`
 * (`{"model": "<id>"}`), plus the pure parsers of their envelopes and the
 * desktop-pet bridge variants (preload.cjs `pipPet.models` /
 * `pipPet.selectModel`, answered by main.cjs over HTTP). The pinned contract
 * is honoured exactly:
 * - GET 200 `{"ok":true,"active":"<id>|","models":[{"id","type","maxModelLen","ownedBy"}]}`;
 *   `active: ""` means the server default decides.
 * - GET catalogue unreadable → 502 `{"ok":false,"error":"...","exitCode":2}`.
 * - POST 200 `{"ok":true,"active":"<id>"}`; 400 `{"ok":false,"error":"...","exitCode":1}`
 *   (empty/unknown/not chat-capable, fail closed); 502 exitCode 2.
 * Anything that is not a well-formed body is an honest failure naming the
 * route — never a fabricated catalogue, never a fake selection.
 */
import type { PetBridgeResult } from '../prompt/bridge.ts';

/** Exit code the transport-failure paths use (the mini loop's code). */
const TRANSPORT_EXIT_CODE = 2;

/** One chat-capable model entry of the live catalogue. */
export interface ModelInfo {
  id: string;
  type?: string;
  maxModelLen?: number;
  ownedBy?: string;
}

/** Honest outcome of a GET /api/models fetch. */
export type ModelsResult =
  | { ok: true; active: string; models: ModelInfo[]; exitCode: number }
  | { ok: false; error: string; exitCode: number };

/** Honest outcome of a POST /api/model selection. */
export type SelectModelResult =
  | { ok: true; active: string; exitCode: number }
  | { ok: false; error: string; exitCode: number };

/** The Electron pet bridges (preload.cjs `pipPet.models` / `selectModel`). */
export type PetModelsBridge = () => Promise<PetBridgeResult>;
export type PetSelectModelBridge = (payload: { model: string }) => Promise<PetBridgeResult>;

function asNumber(value: unknown, fallback: number): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : fallback;
}

function parseModel(value: unknown): ModelInfo | null {
  if (typeof value !== 'object' || value === null) return null;
  const entry = value as Record<string, unknown>;
  if (typeof entry.id !== 'string' || entry.id.length === 0) return null;
  const model: ModelInfo = { id: entry.id };
  if (typeof entry.type === 'string' && entry.type.length > 0) model.type = entry.type;
  if (typeof entry.maxModelLen === 'number' && Number.isFinite(entry.maxModelLen)) {
    model.maxModelLen = entry.maxModelLen;
  }
  if (typeof entry.ownedBy === 'string' && entry.ownedBy.length > 0) model.ownedBy = entry.ownedBy;
  return model;
}

/** Parse the GET /api/models body against the pinned contract. */
export function parseModelsResponse(body: unknown, httpStatus: number): ModelsResult {
  if (typeof body === 'object' && body !== null) {
    const parsed = body as Record<string, unknown>;
    if (parsed.ok === false && typeof parsed.error === 'string') {
      return {
        ok: false,
        error: parsed.error,
        exitCode: asNumber(parsed.exitCode, httpStatus >= 500 ? 2 : 1),
      };
    }
    if (parsed.ok === true && Array.isArray(parsed.models)) {
      const models = parsed.models
        .map(parseModel)
        .filter((model): model is ModelInfo => model !== null);
      return {
        ok: true,
        active: typeof parsed.active === 'string' ? parsed.active : '',
        models,
        exitCode: asNumber(parsed.exitCode, 0),
      };
    }
  }
  return {
    ok: false,
    error: `unexpected response from /api/models (HTTP ${httpStatus})`,
    exitCode: TRANSPORT_EXIT_CODE,
  };
}

/** Parse the POST /api/model body against the pinned contract. */
export function parseSelectModelResponse(body: unknown, httpStatus: number): SelectModelResult {
  if (typeof body === 'object' && body !== null) {
    const parsed = body as Record<string, unknown>;
    if (parsed.ok === true && typeof parsed.active === 'string') {
      return { ok: true, active: parsed.active, exitCode: asNumber(parsed.exitCode, 0) };
    }
    if (parsed.ok === false && typeof parsed.error === 'string') {
      return {
        ok: false,
        error: parsed.error,
        exitCode: asNumber(parsed.exitCode, httpStatus >= 500 ? 2 : 1),
      };
    }
  }
  return {
    ok: false,
    error: `unexpected response from /api/model (HTTP ${httpStatus})`,
    exitCode: TRANSPORT_EXIT_CODE,
  };
}

/** List the chat-capable models the endpoint serves (same-origin path). */
export async function listModels(fetchImpl: typeof fetch = fetch): Promise<ModelsResult> {
  let res: Response;
  try {
    res = await fetchImpl('/api/models');
  } catch (err) {
    const detail = err instanceof Error ? err.message : String(err);
    return {
      ok: false,
      error: `transport failure: could not reach /api/models (${detail})`,
      exitCode: TRANSPORT_EXIT_CODE,
    };
  }
  let body: unknown;
  try {
    body = await res.json();
  } catch {
    return {
      ok: false,
      error: `invalid response from /api/models (HTTP ${res.status})`,
      exitCode: TRANSPORT_EXIT_CODE,
    };
  }
  return parseModelsResponse(body, res.status);
}

/** Select the active model (same-origin path); validated server-side. */
export async function selectModel(
  model: string,
  fetchImpl: typeof fetch = fetch,
): Promise<SelectModelResult> {
  let res: Response;
  try {
    res = await fetchImpl('/api/model', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ model }),
    });
  } catch (err) {
    const detail = err instanceof Error ? err.message : String(err);
    return {
      ok: false,
      error: `transport failure: could not reach /api/model (${detail})`,
      exitCode: TRANSPORT_EXIT_CODE,
    };
  }
  let body: unknown;
  try {
    body = await res.json();
  } catch {
    return {
      ok: false,
      error: `invalid response from /api/model (HTTP ${res.status})`,
      exitCode: TRANSPORT_EXIT_CODE,
    };
  }
  return parseSelectModelResponse(body, res.status);
}

/** List the catalogue through the Electron pet bridge (desktop pet, S3). */
export async function listModelsViaBridge(bridge: PetModelsBridge): Promise<ModelsResult> {
  let result: PetBridgeResult;
  try {
    result = await bridge();
  } catch (err) {
    const detail = err instanceof Error ? err.message : String(err);
    return {
      ok: false,
      error: `models bridge failure: ${detail}`,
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
      error: `invalid response from /api/models (HTTP ${result.status})`,
      exitCode: TRANSPORT_EXIT_CODE,
    };
  }
  return parseModelsResponse(result.body, result.status);
}

/** Select a model through the Electron pet bridge (desktop pet, S3). */
export async function selectModelViaBridge(
  model: string,
  bridge: PetSelectModelBridge,
): Promise<SelectModelResult> {
  let result: PetBridgeResult;
  try {
    result = await bridge({ model });
  } catch (err) {
    const detail = err instanceof Error ? err.message : String(err);
    return {
      ok: false,
      error: `model selection bridge failure: ${detail}`,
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
      error: `invalid response from /api/model (HTTP ${result.status})`,
      exitCode: TRANSPORT_EXIT_CODE,
    };
  }
  return parseSelectModelResponse(result.body, result.status);
}
