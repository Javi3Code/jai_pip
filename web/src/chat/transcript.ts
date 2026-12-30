/**
 * Pure chat/transcript state (T3, S1).
 *
 * The pet window renders the whole conversation as a chat: user messages,
 * assistant replies, `observation` entries (tool proposals, guard verdicts,
 * sandbox output) and inline errors. This module owns the pure half — the
 * GET /api/transcript envelope parser, the chat reducer (populate on an
 * active session, append the turn from POST /api/prompt's additive `messages`
 * field with the existing `response` string as fallback) and the observation
 * classifier. NO DOM, NO fetch, NO React: the network wiring lives in
 * ./client.ts and the panel binds to it through `useReducer`.
 *
 * Invariants:
 * - A transcript result only applies to the session that requested it AND
 *   only while that session's load is in flight — a late answer never
 *   overwrites a turn that already landed, and a result for another session
 *   is dropped.
 * - A failed transcript load is honest: the error is kept and rendered as an
 *   inline error row, never an invented empty conversation.
 * - Roles are the contract's three: user | assistant | observation. A
 *   malformed entry is dropped, never invented into.
 */
import { parseTurnCards, type TurnCard } from './cards.ts';

/** The contract's conversation roles (transcript entries and prompt turns). */
export type ChatRole = 'user' | 'assistant' | 'observation';

/** One conversation turn: the speaker's role and the turn's text. */
export interface ChatMessage {
  role: ChatRole;
  text: string;
}

/** Exit code the transport-failure paths use (the mini loop's code). */
const TRANSPORT_EXIT_CODE = 2;

function asNumber(value: unknown, fallback: number): number {
  return typeof value === 'number' && Number.isFinite(value) ? value : fallback;
}

const ROLES: readonly ChatRole[] = ['user', 'assistant', 'observation'];

/**
 * Parse a contract `messages` array (transcript entries or the additive
 * POST /api/prompt field). Returns `undefined` when the value is not an
 * array — the caller decides whether that is the fallback path — and drops
 * entries that are not well-formed turns.
 */
export function parseChatMessages(value: unknown): ChatMessage[] | undefined {
  if (!Array.isArray(value)) return undefined;
  const messages: ChatMessage[] = [];
  for (const entry of value) {
    if (typeof entry !== 'object' || entry === null) continue;
    const record = entry as Record<string, unknown>;
    if (typeof record.role !== 'string') continue;
    if (!ROLES.includes(record.role as ChatRole)) continue;
    if (typeof record.text !== 'string') continue;
    messages.push({ role: record.role as ChatRole, text: record.text });
  }
  return messages;
}

/** Honest outcome of a GET /api/transcript fetch. */
export type TranscriptResult =
  | {
      ok: true;
      session: string;
      messages: ChatMessage[];
      /** Additive optional structured turn cards (wave 6); absent on older records. */
      cards?: TurnCard[];
      exitCode: number;
    }
  | { ok: false; error: string; exitCode: number };

/**
 * Parse the GET /api/transcript body. Success requires `ok: true`, a string
 * `session` and a `messages` array (empty when the session has no record
 * yet); a 400 failure body carries the honest error; anything else is an
 * honest failure naming the route.
 */
export function parseTranscriptResponse(body: unknown, httpStatus: number): TranscriptResult {
  if (typeof body === 'object' && body !== null) {
    const parsed = body as Record<string, unknown>;
    if (parsed.ok === false && typeof parsed.error === 'string') {
      return { ok: false, error: parsed.error, exitCode: asNumber(parsed.exitCode, 1) };
    }
    if (parsed.ok === true && typeof parsed.session === 'string' && Array.isArray(parsed.messages)) {
      const success: Extract<TranscriptResult, { ok: true }> = {
        ok: true,
        session: parsed.session,
        messages: parseChatMessages(parsed.messages) ?? [],
        exitCode: asNumber(parsed.exitCode, 0),
      };
      const cards = parseTurnCards(parsed.cards);
      if (cards !== undefined) success.cards = cards;
      return success;
    }
  }
  return {
    ok: false,
    error: `unexpected response from /api/transcript (HTTP ${httpStatus})`,
    exitCode: TRANSPORT_EXIT_CODE,
  };
}

/**
 * A rendered row of the chat log. `error` is an inline UI-only row and
 * `card` is a structured turn-card row (wave 6, additive `cards` field).
 */
export type ChatRowKind = ChatRole | 'error' | 'card';
export interface ChatRow {
  kind: ChatRowKind;
  text: string;
  /** Present on `card` rows: the structured turn card to render. */
  card?: TurnCard;
}

/** Full chat view state. */
export interface ChatState {
  /** The session the rows belong to (null when none is held). */
  sessionId: string | null;
  /** The conversation rows, oldest first. */
  rows: ChatRow[];
  /** A transcript fetch is in flight for `sessionId`. */
  loading: boolean;
  /** A transcript (or a submitted turn) has landed for `sessionId`. */
  loaded: boolean;
  /** Honest transcript-load failure, rendered as an inline error row. */
  loadError: string | null;
}

/** The rest pose: no session, no rows, nothing loading. */
export const initialChatState: ChatState = {
  sessionId: null,
  rows: [],
  loading: false,
  loaded: false,
  loadError: null,
};

/** Actions the chat view can dispatch. */
export type ChatAction =
  /** The held session changed: reset the log and start loading it. */
  | { type: 'syncSession'; sessionId: string | null }
  /** GET /api/transcript answered for this session (additive optional cards). */
  | {
      type: 'transcriptLoaded';
      sessionId: string;
      messages: ChatMessage[];
      cards?: TurnCard[];
    }
  /** GET /api/transcript failed for this session. */
  | { type: 'transcriptFailed'; sessionId: string; error: string }
  /**
   * POST /api/prompt answered ok: append the turn from the additive
   * `messages` field, falling back to the submitted prompt + the existing
   * `response` string. An adopted server-minted session id is recorded so
   * the turn stays visible for the new session.
   */
  | {
      type: 'promptSucceeded';
      prompt: string;
      response: string;
      messages?: ChatMessage[];
      cards?: TurnCard[];
      session?: string;
    };

function toRow(message: ChatMessage): ChatRow {
  return { kind: message.role, text: message.text };
}

function toCardRow(card: TurnCard): ChatRow {
  return { kind: 'card', text: card.command, card };
}

/** Pure reducer. Late or mismatched results are dropped, never fabricated in. */
export function chatReducer(state: ChatState, action: ChatAction): ChatState {
  switch (action.type) {
    case 'syncSession':
      if (state.sessionId === action.sessionId) return state;
      return {
        sessionId: action.sessionId,
        rows: [],
        loading: action.sessionId !== null,
        loaded: false,
        loadError: null,
      };
    case 'transcriptLoaded':
      if (action.sessionId !== state.sessionId || !state.loading) return state;
      return {
        ...state,
        rows: [
          ...action.messages.map(toRow),
          ...(action.cards ?? []).map(toCardRow),
        ],
        loading: false,
        loaded: true,
        loadError: null,
      };
    case 'transcriptFailed':
      if (action.sessionId !== state.sessionId || !state.loading) return state;
      return { ...state, loading: false, loaded: false, loadError: action.error };
    case 'promptSucceeded': {
      const turn: ChatRow[] =
        action.messages !== undefined && action.messages.length > 0
          ? action.messages.map(toRow)
          : [
              { kind: 'user', text: action.prompt },
              ...(action.response.length > 0
                ? [{ kind: 'assistant' as const, text: action.response }]
                : []),
            ];
      return {
        sessionId: action.session !== undefined ? action.session : state.sessionId,
        rows: [...state.rows, ...turn, ...(action.cards ?? []).map(toCardRow)],
        loading: false,
        loaded: true,
        loadError: null,
      };
    }
  }
}

/** The rows to render: the log plus an honest load-error row when present. */
export function chatRows(state: ChatState): ChatRow[] {
  if (state.loadError === null) return state.rows;
  return [...state.rows, { kind: 'error', text: state.loadError }];
}

/**
 * Append an inline error row (e.g. the honest submit/offline/STT failure
 * carried by the prompt shell) after the conversation rows. A null or empty
 * error adds nothing.
 */
export function appendInlineError(rows: ChatRow[], error: string | null): ChatRow[] {
  if (error === null || error.length === 0) return rows;
  return [...rows, { kind: 'error', text: error }];
}

/** The structured flavor of one observation row. */
export type ObservationKind = 'proposal' | 'guard' | 'sandbox' | 'observation';

/**
 * Classify an `observation` entry so the log renders it as the right kind of
 * structured row: a tool proposal, a guard verdict or sandbox output. The
 * server's observation text comes from the agent loop (`observationText` in
 * internal/agent/conversation.go), so the patterns follow that shape and
 * fall back to the generic `observation` label — never an invented kind.
 */
export function classifyObservation(text: string): ObservationKind {
  const trimmed = text.trim();
  if (/^proposal\b/i.test(trimmed)) return 'proposal';
  if (/^command\s+["']/.test(trimmed)) {
    if (/\b(denied|deny|guard|verdict)\b/i.test(trimmed)) return 'guard';
    return 'sandbox';
  }
  if (/\bguard\b|\bverdict\b/i.test(trimmed)) return 'guard';
  if (/\bproposal\b/i.test(trimmed)) return 'proposal';
  return 'observation';
}

/** Display label for one observation kind. */
export function observationLabel(kind: ObservationKind): string {
  switch (kind) {
    case 'proposal':
      return 'tool proposal';
    case 'guard':
      return 'guard verdict';
    case 'sandbox':
      return 'sandbox output';
    case 'observation':
      return 'observation';
  }
}
