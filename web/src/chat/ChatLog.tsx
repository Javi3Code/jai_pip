/**
 * The conversation log of the prompt panel (T3, S1).
 *
 * Renders the whole chat as structured rows: user messages, assistant
 * replies (markdown, never a plain-text blob), `observation` entries (tool
 * proposals, guard verdicts and sandbox output as labelled log rows) and
 * inline errors. The log scrolls on its own (index.css `.chat-log`); the
 * panel keeps the `.prompt-response` class on the scrolling container so the
 * existing response-area styling and desktop-pet overrides keep applying.
 */
import type { RefObject } from 'react';

import { Markdown } from './Markdown.tsx';
import {
  boundCardOutput,
  cardExitLabel,
  cardLabel,
  cardShowsOutput,
  isUncertainCard,
  parseRedactionMarker,
  redactionBadgeText,
  type TurnCard,
} from './cards.ts';
import { classifyObservation, observationLabel, type ChatRow } from './transcript.ts';

/**
 * One structured turn card (wave 6, odd/tasks/pip-flow-cards.md S1/S2):
 * the command in monospace, the real phase, the exit code when known, the
 * guard reason for a denial and the bounded sandbox output. A pass is shown
 * ONLY when `card.verified` is literally true (the parser enforces the rule);
 * a proposed card says it was not executed and a denied card never shows
 * output. Styled with the existing observation-row language.
 */
function CardView({ card }: { card: TurnCard }) {
  const exitLabel = cardExitLabel(card);
  const showsOutput = cardShowsOutput(card);
  const uncertain = isUncertainCard(card);
  // The server's redaction marker is rendered honestly as a badge; the text
  // itself is shown exactly as sent (never re-redacted client-side).
  const redactionCount = showsOutput ? parseRedactionMarker(card.output) : null;
  const question =
    card.question !== undefined && card.question.length > 0
      ? card.question
      : 'Reformulate the command or run it yourself.';
  return (
    <article
      className={`chat-card chat-card-${card.phase}${card.verified ? ' chat-card-verified' : ''}${
        uncertain ? ' chat-card-question' : ''
      }`}
      data-role="card"
      data-card-phase={card.phase}
      data-card-verified={card.verified ? 'true' : 'false'}
      data-card-uncertain={uncertain ? 'true' : 'false'}
    >
      <div className="chat-card-head">
        <span className="chat-card-tag">{cardLabel(card)}</span>
        <code className="chat-card-command">{card.command}</code>
        {exitLabel !== null && (
          <span
            className={`chat-card-exit ${
              card.exitCode === 0 ? 'chat-card-exit-ok' : 'chat-card-exit-fail'
            }`}
          >
            {exitLabel}
          </span>
        )}
        {card.verified && <span className="chat-card-verified-badge">verified</span>}
        {redactionCount !== null && (
          <span
            className="chat-card-redaction-badge"
            data-role="redaction-badge"
            data-redaction-count={redactionCount}
          >
            {redactionBadgeText(redactionCount)}
          </span>
        )}
      </div>
      {uncertain ? (
        <>
          <p className="chat-card-reason">
            {card.reason.length > 0 ? card.reason : 'guard could not judge this command'}
          </p>
          <p className="chat-card-question-text" data-role="question">
            {question}
          </p>
        </>
      ) : (
        <>
          {card.phase === 'denied' && (
            <p className="chat-card-reason">
              {card.reason.length > 0 ? card.reason : 'denied by guard'}
            </p>
          )}
          {card.phase === 'failed' && card.reason.length > 0 && (
            <p className="chat-card-reason">{card.reason}</p>
          )}
        </>
      )}
      {showsOutput &&
        (card.output.length > 0 ? (
          <pre className="chat-card-output">{boundCardOutput(card.output)}</pre>
        ) : (
          <span className="chat-card-output-empty">no output</span>
        ))}
    </article>
  );
}

function RowView({ row }: { row: ChatRow }) {
  switch (row.kind) {
    case 'assistant':
      return (
        <article className="chat-row chat-row-assistant" data-role="assistant">
          <Markdown text={row.text} />
        </article>
      );
    case 'observation': {
      const kind = classifyObservation(row.text);
      const redactionCount = parseRedactionMarker(row.text);
      return (
        <div
          className={`chat-row chat-row-observation chat-observation-${kind}`}
          data-role="observation"
          data-observation={kind}
          data-redaction={redactionCount !== null ? 'true' : 'false'}
        >
          <span className="chat-row-tag">{observationLabel(kind)}</span>
          {redactionCount !== null && (
            <span
              className="chat-row-redaction-badge"
              data-role="redaction-badge"
              data-redaction-count={redactionCount}
            >
              {redactionBadgeText(redactionCount)}
            </span>
          )}
          <pre className="chat-row-text">{row.text}</pre>
        </div>
      );
    }
    case 'card':
      return row.card !== undefined ? <CardView card={row.card} /> : null;
    case 'error':
      return (
        <div className="chat-row chat-row-error prompt-error" data-role="error" role="alert">
          {row.text}
        </div>
      );
    case 'user':
      return (
        <div className="chat-row chat-row-user" data-role="user">
          <span className="chat-row-tag">you</span>
          <p className="chat-row-text">{row.text}</p>
        </div>
      );
  }
}

export interface ChatLogProps {
  rows: ChatRow[];
  loading?: boolean;
  logRef?: RefObject<HTMLDivElement | null>;
}

/** The scrollable conversation log of the prompt panel. */
export function ChatLog({ rows, loading = false, logRef }: ChatLogProps) {
  return (
    <div
      className="prompt-response chat-log"
      role="log"
      aria-live="polite"
      aria-label="Conversation"
      ref={logRef}
    >
      {rows.length === 0 && loading && (
        <div className="chat-row chat-row-loading" aria-live="polite">
          Loading conversation…
        </div>
      )}
      {rows.map((row, index) => (
        <RowView key={index} row={row} />
      ))}
    </div>
  );
}
