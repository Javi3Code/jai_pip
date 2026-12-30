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
import { classifyObservation, observationLabel, type ChatRow } from './transcript.ts';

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
      return (
        <div
          className={`chat-row chat-row-observation chat-observation-${kind}`}
          data-role="observation"
          data-observation={kind}
        >
          <span className="chat-row-tag">{observationLabel(kind)}</span>
          <pre className="chat-row-text">{row.text}</pre>
        </div>
      );
    }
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
