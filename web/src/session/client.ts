/**
 * Network wiring for the session routes (B4/B5).
 *
 * Thin same-origin clients for `GET /api/sessions` and
 * `POST /api/sessions/discard`, plus the pure parsers of their envelopes.
 * The frozen `{ok, response|error, exitCode}` family stays exact: the list
 * success is `{"ok": true, "sessions": [...], "exitCode": 0}` (an empty list
 * when the store is disabled — the honest empty signal, never invented
 * records) and the discard success is `{"ok": true, "exitCode": 0}`;
 * failures are `{"ok": false, "error": "...", "exitCode": n}`. Anything that
 * is not a well-formed body becomes an honest failure — never a fabricated
 * list, never a fake success.
 *
 * Wave 6 (odd/tasks/pip-flow-cards.md S2): each entry gains an additive
 * optional `steps` array of typed plan steps (pending, running, verified,
 * denied, failed). The field is parsed honestly and omitted when absent.
 */
import type { PetBridgeResult } from '../prompt/bridge.ts';
import { parseSessionSteps, type SessionStep } from './steps.ts';

/** One entry of the GET /api/sessions list (the selector fields). */
export interface SessionSummary {
  /** The session id (the record's name in the state directory). */
  id: string;
  /** The record status: running | completed | failed | cancelled (server vocabulary). */
  status: string;
  /** The prompt the session was given, when recorded. */
  prompt?: string;
  /** Index of the last completed step (-1 when no step completed). */
  lastCompleted: number;
  repo?: string;
  provider?: string;
  plan?: string[];
  results?: string[];
  /** Additive optional typed plan steps (wave 6); absent on older records. */
  steps?: SessionStep[];
}

/** Honest outcome of a session-list fetch. */
export type SessionsResult =
  | { ok: true; sessions: SessionSummary[]; exitCode: number }
  | { ok: false; error: string; exitCode: number };

/** Honest outcome of a discard attempt. */
export type DiscardResult =
  | { ok: true; exitCode: number }
  | { ok: false; error: string; exitCode: number };

/** Exit code the transport-failure paths use (the mini loop's code). */
const TRANSPORT_EXIT_CODE = 2;

function asNumber(value: unknown, fallback: number): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : fallback;
}

function asOptionalString(value: unknown): string | undefined {
  return typeof value === 'string' && value.length > 0 ? value : undefined;
}

function asOptionalStringList(value: unknown): string[] | undefined {
  if (!Array.isArray(value)) return undefined;
  const items = value.filter((item): item is string => typeof item === 'string');
  return items.length > 0 ? items : undefined;
}

/**
 * Parse one list entry into a SessionSummary, or null when the entry is not
 * a well-formed record (a malformed entry is dropped, never invented into).
 */
function parseSummary(value: unknown): SessionSummary | null {
  if (typeof value !== 'object' || value === null) return null;
  const entry = value as Record<string, unknown>;
  if (typeof entry.id !== 'string' || entry.id.length === 0) return null;
  if (typeof entry.status !== 'string' || entry.status.length === 0) return null;
  const summary: SessionSummary = {
    id: entry.id,
    status: entry.status,
    lastCompleted: asNumber(entry.lastCompleted, 0),
  };
  const prompt = asOptionalString(entry.prompt);
  if (prompt !== undefined) summary.prompt = prompt;
  const repo = asOptionalString(entry.repo);
  if (repo !== undefined) summary.repo = repo;
  const provider = asOptionalString(entry.provider);
  if (provider !== undefined) summary.provider = provider;
  const plan = asOptionalStringList(entry.plan);
  if (plan !== undefined) summary.plan = plan;
  const results = asOptionalStringList(entry.results);
  if (results !== undefined) summary.results = results;
  const steps = parseSessionSteps(entry.steps);
  if (steps !== undefined) summary.steps = steps;
  return summary;
}

/**
 * Parse the GET /api/sessions body. Success requires `ok: true` AND a
 * `sessions` array (always present on success — empty when the store is
 * disabled); malformed entries are dropped, the well-formed ones kept. Every
 * other body is an honest failure naming the route.
 */
export function parseSessionsResponse(body: unknown, httpStatus: number): SessionsResult {
  if (typeof body === 'object' && body !== null) {
    const parsed = body as Record<string, unknown>;
    if (parsed.ok === false && typeof parsed.error === 'string') {
      return { ok: false, error: parsed.error, exitCode: asNumber(parsed.exitCode, 1) };
    }
    if (parsed.ok === true && Array.isArray(parsed.sessions)) {
      const sessions = parsed.sessions
        .map(parseSummary)
        .filter((summary): summary is SessionSummary => summary !== null);
      return { ok: true, sessions, exitCode: asNumber(parsed.exitCode, 0) };
    }
  }
  return {
    ok: false,
    error: `unexpected response from /api/sessions (HTTP ${httpStatus})`,
    exitCode: TRANSPORT_EXIT_CODE,
  };
}

/**
 * Parse the POST /api/sessions/discard body: success `{"ok": true,
 * "exitCode": 0}`, failure `{"ok": false, "error": "...", "exitCode": n}`
 * (400 invalid id, 404 unknown session or disabled store, 409 still
 * running). Anything else is an honest failure — never a fake success.
 */
export function parseDiscardResponse(body: unknown, httpStatus: number): DiscardResult {
  if (typeof body === 'object' && body !== null) {
    const parsed = body as Record<string, unknown>;
    if (parsed.ok === true) {
      return { ok: true, exitCode: asNumber(parsed.exitCode, 0) };
    }
    if (parsed.ok === false && typeof parsed.error === 'string') {
      return { ok: false, error: parsed.error, exitCode: asNumber(parsed.exitCode, 1) };
    }
  }
  return {
    ok: false,
    error: `unexpected response from /api/sessions/discard (HTTP ${httpStatus})`,
    exitCode: TRANSPORT_EXIT_CODE,
  };
}

/**
 * Display label for a session status. The server vocabulary is
 * running/completed/failed/cancelled; an unknown status is never relabelled
 * into a known one — it renders as-is, and an empty status reads "unknown".
 */
export function statusLabel(status: string): string {
  switch (status) {
    case 'running':
    case 'completed':
    case 'failed':
    case 'cancelled':
      return status;
    default:
      return status.length > 0 ? status : 'unknown';
  }
}

/** The Electron pet bridge for the session list (preload `pipPet.sessions`). */
export type PetSessionsBridge = () => Promise<PetBridgeResult>;

/** List the durable session records (most recently active first). */
export async function listSessions(): Promise<SessionsResult> {
  let res: Response;
  try {
    res = await fetch('/api/sessions');
  } catch (err) {
    const detail = err instanceof Error ? err.message : String(err);
    return {
      ok: false,
      error: `transport failure: could not reach /api/sessions (${detail})`,
      exitCode: TRANSPORT_EXIT_CODE,
    };
  }

  let body: unknown;
  try {
    body = await res.json();
  } catch {
    return {
      ok: false,
      error: `invalid response from /api/sessions (HTTP ${res.status})`,
      exitCode: TRANSPORT_EXIT_CODE,
    };
  }
  return parseSessionsResponse(body, res.status);
}

/** Discard a session: delete its record file (its residues). */
export async function discardSession(session: string): Promise<DiscardResult> {
  let res: Response;
  try {
    res = await fetch('/api/sessions/discard', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ session }),
    });
  } catch (err) {
    const detail = err instanceof Error ? err.message : String(err);
    return {
      ok: false,
      error: `transport failure: could not reach /api/sessions/discard (${detail})`,
      exitCode: TRANSPORT_EXIT_CODE,
    };
  }

  let body: unknown;
  try {
    body = await res.json();
  } catch {
    return {
      ok: false,
      error: `invalid response from /api/sessions/discard (HTTP ${res.status})`,
      exitCode: TRANSPORT_EXIT_CODE,
    };
  }
  return parseDiscardResponse(body, res.status);
}
/**
 * List the durable session records through the Electron pet bridge (desktop
 * pet, wave 6): the file:// pet page cannot reach pip serve same-origin, so
 * the additive `steps` and `provider` data of GET /api/sessions crosses the
 * main process like the transcript and model calls do. Normalisation is the
 * same parser as the browser path; an offline bridge is honest.
 */
export async function listSessionsViaBridge(bridge: PetSessionsBridge): Promise<SessionsResult> {
  let result: PetBridgeResult;
  try {
    result = await bridge();
  } catch (err) {
    const detail = err instanceof Error ? err.message : String(err);
    return {
      ok: false,
      error: `sessions bridge failure: ${detail}`,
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
      error: `invalid response from /api/sessions (HTTP ${result.status})`,
      exitCode: TRANSPORT_EXIT_CODE,
    };
  }
  return parseSessionsResponse(result.body, result.status);
}
