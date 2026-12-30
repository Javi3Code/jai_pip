/**
 * Pure turn cards (wave 6, odd/tasks/pip-flow-cards.md S1/S2).
 *
 * The server's additive optional `cards` array of POST /api/prompt and
 * GET /api/transcript carries, as structured records, what was proposed and
 * what really came out: the command, the guard verdict, the sandbox output,
 * the exit code and the reason. This module owns the pure half: the honest
 * parser and the presentation helpers the chat renders. NO DOM, NO fetch.
 *
 * Honesty invariant (S2): `verified` is true ONLY when the guard allowed the
 * command, it really ran and exited 0 — never for a proposal, a denial, a
 * failure or an unknown outcome. The parser enforces that rule even when a
 * malformed body claims otherwise, and an absent `cards` field stays
 * `undefined` so older records keep rendering their observation rows.
 */

/** The contract's card phases. */
export type CardPhase = 'proposed' | 'executed' | 'denied' | 'failed';

/** Every phase the contract names, in order. */
export const CARD_PHASES: readonly CardPhase[] = ['proposed', 'executed', 'denied', 'failed'];

/** One structured turn card (the additive `cards` entry). */
export interface TurnCard {
  /** The exact command the agent proposed or ran. */
  command: string;
  /** proposed | executed | denied | failed — the real outcome. */
  phase: CardPhase;
  /** True ONLY when the guard allowed, the command ran and exited 0. */
  verified: boolean;
  /** The exit code when known (omitted when the outcome has none). */
  exitCode?: number;
  /** The bounded sandbox output (never shown for a denied proposal). */
  output: string;
  /** The guard rule reason for a denial (empty otherwise). */
  reason: string;
  /**
   * Additive optional field (wave 7, odd/tasks/pip-audit-ask.md S3): true
   * when the guard could not judge the proposal and PIP asks the owner
   * instead of pretending it was a plain denial. Absent/false otherwise.
   */
  uncertain?: boolean;
  /**
   * Additive optional field: the question addressed to the owner, present
   * only when `uncertain` is true. Never invented for a plain denial.
   */
  question?: string;
}

/** Visible-bound default for rendered card output (characters kept). */
export const CARD_OUTPUT_LIMIT = 400;

function parseCard(value: unknown): TurnCard | null {
  if (typeof value !== 'object' || value === null) return null;
  const entry = value as Record<string, unknown>;
  if (typeof entry.command !== 'string' || entry.command.trim().length === 0) return null;
  if (typeof entry.phase !== 'string' || !CARD_PHASES.includes(entry.phase as CardPhase)) {
    return null;
  }
  const phase = entry.phase as CardPhase;
  const exitCode =
    typeof entry.exitCode === 'number' && Number.isFinite(entry.exitCode)
      ? entry.exitCode
      : undefined;
  // An uncertain proposal is a question to the owner: only a literal boolean
  // `true` counts, and it can never become a verified pass.
  const uncertain = entry.uncertain === true;
  // The honesty rule: a pass is claimed ONLY when the command really ran and
  // exited 0. A proposed, denied, failed or uncertain card never verifies,
  // even if the record says verified: true.
  const verified =
    !uncertain && entry.verified === true && phase === 'executed' && exitCode === 0;
  const card: TurnCard = {
    command: entry.command,
    phase,
    verified,
    output: typeof entry.output === 'string' ? entry.output : '',
    reason: typeof entry.reason === 'string' ? entry.reason : '',
  };
  if (exitCode !== undefined) card.exitCode = exitCode;
  if (typeof entry.uncertain === 'boolean') card.uncertain = entry.uncertain;
  if (uncertain) {
    // The question exists only on an uncertain card; a missing/non-string
    // question becomes an empty string the UI fills with an honest fallback.
    card.question = typeof entry.question === 'string' ? entry.question : '';
  }
  return card;
}

/**
 * Parse a contract `cards` array. Returns `undefined` when the value is not
 * an array (an older record without the additive field) and drops entries
 * that are not well-formed cards — never invents a card.
 */
export function parseTurnCards(value: unknown): TurnCard[] | undefined {
  if (!Array.isArray(value)) return undefined;
  const cards: TurnCard[] = [];
  for (const entry of value) {
    const card = parseCard(entry);
    if (card !== null) cards.push(card);
  }
  return cards;
}

/**
 * Bound card output honestly: short text stays exact; long text is cut to
 * `limit` characters with a visible truncation marker naming the remainder.
 */
export function boundCardOutput(output: string, limit: number = CARD_OUTPUT_LIMIT): string {
  if (output.length <= limit) return output;
  const hidden = output.length - limit;
  return `${output.slice(0, limit)}\n… truncated (${hidden} more characters)`;
}

/**
 * The card's role label. A pass is only ever named `executed` (verified is
 * displayed by its own badge); an unverified execution says so, a proposal is
 * visibly not executed and a denial names the guard verdict.
 */
export function cardLabel(card: TurnCard): string {
  if (isUncertainCard(card)) return 'question for owner · not executed';
  switch (card.phase) {
    case 'proposed':
      return 'proposed · not executed';
    case 'executed':
      return card.verified ? 'executed' : 'executed · unverified';
    case 'denied':
      return 'denied · guard';
    case 'failed':
      return 'failed';
  }
}

/** Whether the card is an uncertain proposal addressed to the owner (S3). */
export function isUncertainCard(card: TurnCard): boolean {
  return card.uncertain === true;
}

/** The exit-code badge text, or null when the phase carries no exit code. */
export function cardExitLabel(card: TurnCard): string | null {
  if (isUncertainCard(card)) return null;
  if (card.phase !== 'executed' && card.phase !== 'failed') return null;
  return card.exitCode !== undefined ? `exit ${card.exitCode}` : 'exit unknown';
}

/**
 * Whether the card may render an output block: executed and failed outcomes
 * only — a denied card never shows output (its reason names the guard rule),
 * an uncertain proposal has not run and a proposal has not run at all.
 */
export function cardShowsOutput(card: TurnCard): boolean {
  if (isUncertainCard(card)) return false;
  return card.phase === 'executed' || card.phase === 'failed';
}

/**
 * Recognise the server's honest redaction marker at the end of stored text:
 * `… [N secret(s) redacted]`. Returns N (never negative) or null. The text
 * itself is never rewritten or re-redacted client-side.
 */
export function parseRedactionMarker(text: string): number | null {
  const match = /…\s*\[(\d+)\s+secret\(s\)\s+redacted\]\s*$/.exec(text);
  if (!match) return null;
  const count = Number(match[1]);
  return Number.isFinite(count) ? count : null;
}

/** The visible badge text for a server-redacted text (never "hidden"). */
export function redactionBadgeText(count: number): string {
  return `${count} secret(s) redacted`;
}
