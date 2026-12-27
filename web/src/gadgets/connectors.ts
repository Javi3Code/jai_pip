/**
 * The faust-declared gadget connectors (S2/T4 frontend).
 *
 * Thin same-origin client for `GET /api/gadgets` — the repo's faust-declared
 * gadget connectors resolved by `pip serve` exclusively through the faust
 * public reads — plus the pure mapping of each connector to a `GadgetMount`
 * registered through the public rack SDK (../rack/index.ts).
 *
 * The frozen envelope stays exact (the {ok, response|error, exitCode} family,
 * additive fields only): success is `{"ok": true, "gadgets": [...],
 * "exitCode": 0}` — "gadgets" always present, an empty array when the manifest
 * declares none ("none declared", never an error) — failure is `{"ok": false,
 * "error": "...", "exitCode": n}` with the additive `faustExitCode` (omitempty)
 * preserving the faust exit-code mapping (1-5) on a typed faust failure only.
 * Failures are reported verbatim — never a fake empty list, never a fake
 * success; unknown grant statuses pass through verbatim, never relabelled.
 *
 * The grant boundary (risk item 2 — capability display must never become a
 * grant or bypass path): a connector pill is display only. Pressing it NEVER
 * performs a request of any kind (never a grant request, never a spawn): an
 * ungranted/expired connector reports an honest not-granted failure through
 * the reportFailure channel (the shell's gadgetFailed), and even a granted
 * connector reports honestly that it is a declared surface PIP never executes
 * — enabling stays the owner's decision (jai_faust grant), never PIP's.
 *
 * Ids are namespaced under FAUST_CONNECTOR_ID_PREFIX so a connector can never
 * collide with the base rack's own slot ids (stt, tts, copy, new-session,
 * sessions, progression, skins).
 */

import type { GadgetMount } from '../rack/registry.ts';

/** One faust-declared gadget connector returned by GET /api/gadgets. */
export interface ConnectorSummary {
  /** The stable dock id: "hook", "procedure", "budget" or "service:<name>". */
  id: string;
  /** The declared surface family (hook | procedure | budget | service). */
  kind: string;
  /** The dock label: the family name, or the service name. */
  name: string;
  /**
   * The honest grant status (granted | not_granted | expired), passed through
   * verbatim from the store-computed capability status; a status the server
   * omits fails closed to "unknown", never to granted. Unknown statuses ride
   * verbatim — never relabelled into the known vocabulary.
   */
  status: string;
  /** The faust capability identity of the declared surface, when it has one. */
  capabilityId?: string;
  /** The declared command of a service connector. */
  cmd?: string;
  /** The declared working directory of a service connector. */
  cwd?: string;
}

/** Honest outcome of a gadget-connector fetch. */
export type GadgetsResult =
  | { ok: true; gadgets: ConnectorSummary[]; exitCode: number }
  | { ok: false; error: string; exitCode: number; faustExitCode?: number };

/** Exit code the transport-failure paths use (the mini loop's code). */
const TRANSPORT_EXIT_CODE = 2;

function asNumber(value: unknown, fallback: number): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : fallback;
}

function asOptionalString(value: unknown): string | undefined {
  return typeof value === 'string' && value.length > 0 ? value : undefined;
}

function asOptionalNumber(value: unknown): number | undefined {
  return typeof value === 'number' && Number.isFinite(value) ? value : undefined;
}

/**
 * Parse one list entry into a ConnectorSummary, or null when the entry is not
 * a well-formed record (a malformed entry is dropped, never invented into).
 * A missing grant status fails closed to "unknown" — never to granted.
 */
function parseConnector(value: unknown): ConnectorSummary | null {
  if (typeof value !== 'object' || value === null) return null;
  const entry = value as Record<string, unknown>;
  const id = asOptionalString(entry.id);
  const kind = asOptionalString(entry.kind);
  const name = asOptionalString(entry.name);
  if (id === undefined || kind === undefined || name === undefined) return null;
  const status = asOptionalString(entry.status) ?? 'unknown';
  const connector: ConnectorSummary = { id, kind, name, status };
  const capabilityId = asOptionalString(entry.capabilityId);
  if (capabilityId !== undefined) connector.capabilityId = capabilityId;
  const cmd = asOptionalString(entry.cmd);
  if (cmd !== undefined) connector.cmd = cmd;
  const cwd = asOptionalString(entry.cwd);
  if (cwd !== undefined) connector.cwd = cwd;
  return connector;
}

/**
 * Parse the GET /api/gadgets body. Success requires `ok: true` AND a
 * `gadgets` array (always present on success — empty when the manifest
 * declares none, "none declared", never an error); malformed entries are
 * dropped, the well-formed ones kept. Every other body is an honest failure —
 * never a fabricated empty list, never a fake success. On a failure the
 * server's error and exitCode ride verbatim and the additive faustExitCode is
 * preserved only when present (a local condition never masquerades as a faust
 * exit code).
 */
export function parseGadgetsResponse(body: unknown, httpStatus: number): GadgetsResult {
  if (typeof body === 'object' && body !== null) {
    const parsed = body as Record<string, unknown>;
    if (parsed.ok === false && typeof parsed.error === 'string') {
      const failure: { ok: false; error: string; exitCode: number; faustExitCode?: number } = {
        ok: false,
        error: parsed.error,
        exitCode: asNumber(parsed.exitCode, 1),
      };
      const faustExitCode = asOptionalNumber(parsed.faustExitCode);
      if (faustExitCode !== undefined) failure.faustExitCode = faustExitCode;
      return failure;
    }
    if (parsed.ok === true && Array.isArray(parsed.gadgets)) {
      const gadgets = parsed.gadgets
        .map(parseConnector)
        .filter((connector): connector is ConnectorSummary => connector !== null);
      return { ok: true, gadgets, exitCode: asNumber(parsed.exitCode, 0) };
    }
  }
  return {
    ok: false,
    error: `unexpected response from /api/gadgets (HTTP ${httpStatus})`,
    exitCode: TRANSPORT_EXIT_CODE,
  };
}

/**
 * List the repo's faust-declared gadget connectors (GET /api/gadgets). The
 * fetch implementation is injectable for tests (the tts client pattern); the
 * server is never touched in tests. Every failure path is honest and names the
 * route — never a fake empty list, never a fake success.
 */
export async function listGadgetConnectors(
  fetchImpl: typeof fetch = fetch,
): Promise<GadgetsResult> {
  let res: Response;
  try {
    res = await fetchImpl('/api/gadgets');
  } catch (err) {
    const detail = err instanceof Error ? err.message : String(err);
    return {
      ok: false,
      error: `transport failure: could not reach /api/gadgets (${detail})`,
      exitCode: TRANSPORT_EXIT_CODE,
    };
  }

  let body: unknown;
  try {
    body = await res.json();
  } catch {
    return {
      ok: false,
      error: `invalid response from /api/gadgets (HTTP ${res.status})`,
      exitCode: TRANSPORT_EXIT_CODE,
    };
  }
  return parseGadgetsResponse(body, res.status);
}

/**
 * The id namespace faust connectors mount under. The base rack's own slot ids
 * (stt, tts, copy, new-session, sessions, progression, skins) never live
 * under it, so a connector id can never collide with them.
 */
export const FAUST_CONNECTOR_ID_PREFIX = 'faust:';

/** The rack slot id of a connector: the namespace plus the dock id. */
export function connectorMountId(id: string): string {
  return FAUST_CONNECTOR_ID_PREFIX + id;
}

/**
 * The pill label of a connector: its dock name and its honest grant status,
 * verbatim (an unknown status rides as-is; the parser fails a missing status
 * closed to "unknown", never to granted).
 */
export function connectorLabel(connector: ConnectorSummary): string {
  return `${connector.name} (${connector.status})`;
}

/** Wiring the scene provides so the mount stays pure and testable. */
export interface ConnectorMountOptions {
  /** Honest failure channel: the shell renders the message (gadgetFailed). */
  reportFailure: (error: string) => void;
}

/**
 * Map one connector to its rack mount. The pill is display only: the press
 * performs NO request of any kind (never a grant request, never a spawn) and
 * reports its honest outcome through the failure channel —
 *
 * - not granted / expired / unknown: an honest not-granted failure — PIP
 *   never grants or enables (the owner decides, e.g. jai_faust grant
 *   --propose);
 * - granted: honest too — a declared surface only, which PIP never executes
 *   (faust reads never execute); enabling stays the owner's decision.
 *
 * The active indicator lights only for a granted connector — the grant status
 * stays visible and honest, and never becomes a grant or bypass path.
 */
export function connectorToMount(
  connector: ConnectorSummary,
  options: ConnectorMountOptions,
): GadgetMount {
  return {
    id: connectorMountId(connector.id),
    label: connectorLabel(connector),
    active: connector.status === 'granted',
    onPress: () => {
      if (connector.status === 'granted') {
        options.reportFailure(
          `faust connector "${connector.id}" is granted — a declared surface only; ` +
            `PIP never executes or spawns it (faust reads never execute; enabling stays the owner's decision)`,
        );
        return;
      }
      options.reportFailure(
        `faust connector "${connector.id}" is ${connector.status} — not granted; ` +
          `PIP never grants or enables connectors (the owner decides, e.g. jai_faust grant --propose)`,
      );
    },
  };
}

/**
 * Map a fetch result to the rack mounts. A bare manifest (an empty list)
 * mounts nothing — never an error. A failure mounts nothing and reports the
 * server's error verbatim through the failure channel (with the additive
 * faust exit code when present) — never a fake empty success.
 */
export function mountConnectors(
  result: GadgetsResult,
  reportFailure: (error: string) => void,
): GadgetMount[] {
  if (!result.ok) {
    const faustDetail =
      result.faustExitCode !== undefined ? ` (faust exit code ${result.faustExitCode})` : '';
    reportFailure(`faust gadgets: ${result.error}${faustDetail} — no connectors mounted`);
    return [];
  }
  return result.gadgets.map((connector) => connectorToMount(connector, { reportFailure }));
}