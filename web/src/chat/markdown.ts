/**
 * Pure-TypeScript markdown parser for assistant chat text (T3, S1).
 *
 * Assistant replies render as markdown: headings, bold/italic, inline code,
 * fenced code blocks with a language label, ordered/unordered lists and
 * links. This module owns the parsing only: it turns the raw model string
 * into a SAFE structured AST — never HTML, never a string of tags — and
 * ./Markdown.tsx maps that AST to React elements. Raw model output is data:
 * an HTML-looking line parses as a literal text node, so no model reply can
 * inject markup (no dangerouslySetInnerHTML, no new dependency).
 *
 * Invariants:
 * - Unclosed emphasis/inline-code markers stay literal text.
 * - Underscores inside words (snake_case) are never emphasis.
 * - A link whose href is not http(s)/mailto/relative stays literal text
 *   (an unsafe scheme never becomes a link node).
 * - A fenced code block's body is never inline-parsed; an unclosed fence
 *   consumes the remaining lines.
 */

/** One inline node of a markdown block. */
export type InlineNode =
  | { type: 'text'; text: string }
  | { type: 'code'; text: string }
  | { type: 'strong'; children: InlineNode[] }
  | { type: 'em'; children: InlineNode[] }
  | { type: 'link'; href: string; children: InlineNode[] }
  | { type: 'break' };

/** One block of a markdown document. */
export type MarkdownBlock =
  | { type: 'heading'; level: 1 | 2 | 3 | 4 | 5 | 6; children: InlineNode[] }
  | { type: 'paragraph'; children: InlineNode[] }
  | { type: 'code'; language: string; code: string }
  | { type: 'list'; ordered: boolean; start: number; items: InlineNode[][] };

const SCHEME = /^([a-z][a-z0-9+.-]*):/i;

/**
 * True when `href` is safe to place in an anchor: an http, https or mailto
 * URL, or a relative target. Anything else (javascript:, data:, vbscript:,
 * empty, or containing whitespace/control characters) is rejected and the
 * link syntax stays literal text.
 */
export function isSafeHref(href: string): boolean {
  const trimmed = href.trim();
  if (trimmed.length === 0) return false;
  if (/[\s\u0000-\u001f]/.test(trimmed)) return false;
  const match = SCHEME.exec(trimmed);
  if (!match) return true; // relative target
  const scheme = match[1].toLowerCase();
  return scheme === 'http' || scheme === 'https' || scheme === 'mailto';
}

function isWordChar(ch: string): boolean {
  return ch.length > 0 && /[A-Za-z0-9]/.test(ch);
}

/** Parse the inline content of one line/paragraph into nodes. */
export function parseInlineMarkdown(source: string): InlineNode[] {
  return parseInline(source);
}

function parseInline(text: string): InlineNode[] {
  const nodes: InlineNode[] = [];
  let buffer = '';
  const flush = () => {
    if (buffer.length > 0) {
      nodes.push({ type: 'text', text: buffer });
      buffer = '';
    }
  };
  let i = 0;
  while (i < text.length) {
    const ch = text[i];
    if (ch === '\n') {
      flush();
      nodes.push({ type: 'break' });
      i += 1;
      continue;
    }
    if (ch === '`') {
      let run = 0;
      while (text[i + run] === '`') run += 1;
      const fence = '`'.repeat(run);
      const close = text.indexOf(fence, i + run);
      if (close !== -1 && close > i + run) {
        flush();
        let content = text.slice(i + run, close);
        if (
          content.length >= 2 &&
          content.startsWith(' ') &&
          content.endsWith(' ') &&
          content.trim().length > 0
        ) {
          content = content.slice(1, -1);
        }
        nodes.push({ type: 'code', text: content });
        i = close + run;
        continue;
      }
    }
    if (ch === '[') {
      const link = parseLinkAt(text, i);
      if (link !== null) {
        flush();
        nodes.push(link.node);
        i = link.next;
        continue;
      }
    }
    if (ch === '*' || ch === '_') {
      const emphasis = parseEmphasisAt(text, i);
      if (emphasis !== null) {
        flush();
        nodes.push(emphasis.node);
        i = emphasis.next;
        continue;
      }
    }
    buffer += ch;
    i += 1;
  }
  flush();
  return nodes;
}

function parseLinkAt(
  text: string,
  start: number,
): { node: InlineNode; next: number } | null {
  if (text[start] !== '[') return null;
  let depth = 0;
  let labelEnd = -1;
  for (let j = start; j < text.length; j += 1) {
    const c = text[j];
    if (c === '[') depth += 1;
    else if (c === ']') {
      depth -= 1;
      if (depth === 0) {
        labelEnd = j;
        break;
      }
    } else if (c === '\n') return null;
  }
  if (labelEnd === -1 || text[labelEnd + 1] !== '(') return null;
  let paren = 0;
  let hrefEnd = -1;
  for (let j = labelEnd + 1; j < text.length; j += 1) {
    const c = text[j];
    if (c === '(') paren += 1;
    else if (c === ')') {
      paren -= 1;
      if (paren === 0) {
        hrefEnd = j;
        break;
      }
    } else if (c === '\n') return null;
  }
  if (hrefEnd === -1) return null;
  const label = text.slice(start + 1, labelEnd);
  const href = text.slice(labelEnd + 2, hrefEnd).trim();
  if (!isSafeHref(href)) return null;
  return {
    node: { type: 'link', href, children: parseInline(label) },
    next: hrefEnd + 1,
  };
}

function parseEmphasisAt(
  text: string,
  start: number,
): { node: InlineNode; next: number } | null {
  const ch = text[start];
  if (ch !== '*' && ch !== '_') return null;
  const prev = start > 0 ? text[start - 1] : '';
  if (ch === '_' && isWordChar(prev)) return null; // snake_case stays literal
  const double = text[start + 1] === ch;
  if (double) {
    const inner = text[start + 2];
    if (inner === undefined || inner === ' ' || inner === '\n') return null;
    const close = findClose(text, start + 2, ch + ch, ch);
    if (close === -1) return null;
    return {
      node: { type: 'strong', children: parseInline(text.slice(start + 2, close)) },
      next: close + 2,
    };
  }
  const inner = text[start + 1];
  if (inner === undefined || inner === ' ' || inner === '\n') return null;
  const close = findClose(text, start + 1, ch, ch);
  if (close === -1) return null;
  return {
    node: { type: 'em', children: parseInline(text.slice(start + 1, close)) },
    next: close + 1,
  };
}

function findClose(text: string, from: number, marker: string, ch: string): number {
  let idx = text.indexOf(marker, from);
  while (idx !== -1) {
    const before = idx > 0 ? text[idx - 1] : '';
    const after = text[idx + marker.length] ?? '';
    const flanked = before !== '' && before !== ' ' && before !== '\n';
    const notLonger = marker.length > 1 || after !== ch;
    const boundary = ch !== '_' || !isWordChar(after);
    const notDoubleTail = marker.length > 1 || before !== ch;
    if (flanked && notLonger && boundary && notDoubleTail) return idx;
    idx = text.indexOf(marker, idx + 1);
  }
  return -1;
}

function listItem(
  line: string,
): { ordered: boolean; number: number; text: string } | null {
  const unordered = /^\s*[-*+]\s+(.*)$/.exec(line);
  if (unordered) return { ordered: false, number: 1, text: unordered[1] };
  const ordered = /^\s*(\d+)[.)]\s+(.*)$/.exec(line);
  if (ordered) return { ordered: true, number: Number(ordered[1]), text: ordered[2] };
  return null;
}

/** Parse a full markdown document into blocks. Pure, never throws. */
export function parseMarkdown(source: string): MarkdownBlock[] {
  const lines = source.replace(/\r\n?/g, '\n').split('\n');
  const blocks: MarkdownBlock[] = [];
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    if (line.trim().length === 0) {
      i += 1;
      continue;
    }
    const fence = /^```(.*)$/.exec(line);
    if (fence) {
      const info = fence[1].trim();
      const language = info.length > 0 ? info.split(/\s+/)[0] : '';
      i += 1;
      const codeLines: string[] = [];
      while (i < lines.length && !/^```/.test(lines[i])) {
        codeLines.push(lines[i]);
        i += 1;
      }
      if (i < lines.length) i += 1; // closing fence
      blocks.push({ type: 'code', language, code: codeLines.join('\n') });
      continue;
    }
    const heading = /^(#{1,6})\s+(.*)$/.exec(line);
    if (heading) {
      const level = heading[1].length as 1 | 2 | 3 | 4 | 5 | 6;
      const text = heading[2].replace(/\s+#+\s*$/, '').trim();
      blocks.push({ type: 'heading', level, children: parseInline(text) });
      i += 1;
      continue;
    }
    const first = listItem(line);
    if (first !== null) {
      const ordered = first.ordered;
      const start = ordered ? first.number : 1;
      const items: InlineNode[][] = [];
      while (i < lines.length) {
        const item = listItem(lines[i]);
        if (item === null || item.ordered !== ordered) break;
        items.push(parseInline(item.text));
        i += 1;
      }
      blocks.push({ type: 'list', ordered, start, items });
      continue;
    }
    const paraLines: string[] = [];
    while (i < lines.length) {
      const current = lines[i];
      if (current.trim().length === 0) break;
      if (/^```/.test(current)) break;
      if (/^#{1,6}\s+/.test(current)) break;
      if (listItem(current) !== null) break;
      paraLines.push(current.trim());
      i += 1;
    }
    blocks.push({ type: 'paragraph', children: parseInline(paraLines.join('\n')) });
  }
  return blocks;
}
