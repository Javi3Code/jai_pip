/**
 * React renderer for the safe markdown AST (T3, S1).
 *
 * ./markdown.ts parses raw model text into structured nodes; this component
 * maps those nodes to React elements — never HTML strings, never
 * dangerouslySetInnerHTML. Fenced code blocks render with their language
 * label and an honest copy control (a clipboard refusal says so instead of
 * pretending the copy worked).
 */
import { createElement, useEffect, useRef, useState, type ReactNode } from 'react';

import { parseMarkdown, type InlineNode } from './markdown.ts';

function renderInline(nodes: InlineNode[]): ReactNode[] {
  return nodes.map((node, index) => {
    switch (node.type) {
      case 'text':
        return node.text;
      case 'code':
        return (
          <code key={index} className="md-inline-code">
            {node.text}
          </code>
        );
      case 'strong':
        return <strong key={index}>{renderInline(node.children)}</strong>;
      case 'em':
        return <em key={index}>{renderInline(node.children)}</em>;
      case 'link':
        return (
          <a
            key={index}
            className="md-link"
            href={node.href}
            target="_blank"
            rel="noopener noreferrer"
          >
            {renderInline(node.children)}
          </a>
        );
      case 'break':
        return <br key={index} />;
    }
  });
}

type CopyState = 'idle' | 'copied' | 'failed';

function CodeBlock({ language, code }: { language: string; code: string }) {
  const [copyState, setCopyState] = useState<CopyState>('idle');
  const timerRef = useRef<number | null>(null);
  useEffect(
    () => () => {
      if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    },
    [],
  );
  const label = language.length > 0 ? language : 'text';
  const copy = () => {
    const clipboard = typeof navigator !== 'undefined' ? navigator.clipboard : undefined;
    if (!clipboard || typeof clipboard.writeText !== 'function') {
      setCopyState('failed');
      return;
    }
    void clipboard.writeText(code).then(
      () => {
        setCopyState('copied');
        if (timerRef.current !== null) window.clearTimeout(timerRef.current);
        timerRef.current = window.setTimeout(() => setCopyState('idle'), 1200);
      },
      () => setCopyState('failed'),
    );
  };
  return (
    <div className="md-code">
      <div className="md-code-head">
        <span className="md-code-lang">{label}</span>
        <button
          type="button"
          className="md-code-copy"
          aria-label={`Copy ${label} code`}
          onClick={copy}
        >
          {copyState === 'copied' ? 'Copied' : copyState === 'failed' ? 'Copy failed' : 'Copy'}
        </button>
      </div>
      <pre className="md-code-body">
        <code>{code}</code>
      </pre>
    </div>
  );
}

/** Render assistant markdown text as safe React elements. */
export function Markdown({ text }: { text: string }) {
  const blocks = parseMarkdown(text);
  return (
    <div className="md">
      {blocks.map((block, index) => {
        switch (block.type) {
          case 'heading':
            return createElement(
              `h${block.level}`,
              { key: index, className: 'md-heading' },
              renderInline(block.children),
            );
          case 'paragraph':
            return (
              <p key={index} className="md-paragraph">
                {renderInline(block.children)}
              </p>
            );
          case 'code':
            return <CodeBlock key={index} language={block.language} code={block.code} />;
          case 'list':
            return block.ordered ? (
              <ol key={index} className="md-list md-list-ordered" start={block.start}>
                {block.items.map((item, itemIndex) => (
                  <li key={itemIndex}>{renderInline(item)}</li>
                ))}
              </ol>
            ) : (
              <ul key={index} className="md-list">
                {block.items.map((item, itemIndex) => (
                  <li key={itemIndex}>{renderInline(item)}</li>
                ))}
              </ul>
            );
        }
      })}
    </div>
  );
}
