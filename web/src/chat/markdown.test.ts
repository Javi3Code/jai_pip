// Unit tests for the pure-TypeScript markdown parser (T3, S1).
// The renderer builds a safe structured AST — never HTML strings — so the
// parser is asserted directly: headings, emphasis, inline code, fenced code
// blocks with a language, ordered/unordered lists and links. Raw model
// output stays data: an HTML-looking line parses as literal text.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { isSafeHref, parseInlineMarkdown, parseMarkdown } from './markdown.ts';

test('headings parse with their level and inline content', () => {
  const blocks = parseMarkdown('# Title\n\n### Shrink me\n\n###### Deep');
  assert.deepEqual(blocks, [
    { type: 'heading', level: 1, children: [{ type: 'text', text: 'Title' }] },
    { type: 'heading', level: 3, children: [{ type: 'text', text: 'Shrink me' }] },
    { type: 'heading', level: 6, children: [{ type: 'text', text: 'Deep' }] },
  ]);
});

test('a paragraph parses bold, italic and inline code as structured nodes', () => {
  const blocks = parseMarkdown('Some **bold** and *italic* and `code`.');
  assert.equal(blocks.length, 1);
  assert.equal(blocks[0].type, 'paragraph');
  if (blocks[0].type !== 'paragraph') return;
  assert.deepEqual(blocks[0].children, [
    { type: 'text', text: 'Some ' },
    { type: 'strong', children: [{ type: 'text', text: 'bold' }] },
    { type: 'text', text: ' and ' },
    { type: 'em', children: [{ type: 'text', text: 'italic' }] },
    { type: 'text', text: ' and ' },
    { type: 'code', text: 'code' },
    { type: 'text', text: '.' },
  ]);
});

test('emphasis nests inside strong and keeps inner markup', () => {
  const nodes = parseInlineMarkdown('**bold and *italic* inside**');
  assert.deepEqual(nodes, [
    {
      type: 'strong',
      children: [
        { type: 'text', text: 'bold and ' },
        { type: 'em', children: [{ type: 'text', text: 'italic' }] },
        { type: 'text', text: ' inside' },
      ],
    },
  ]);
});

test('underscores inside words stay literal', () => {
  const blocks = parseMarkdown('snake_case_name stays literal');
  assert.deepEqual(blocks, [
    { type: 'paragraph', children: [{ type: 'text', text: 'snake_case_name stays literal' }] },
  ]);
});

test('asterisks surrounded by spaces are not emphasis', () => {
  assert.deepEqual(parseInlineMarkdown('2 * 3 * 4'), [{ type: 'text', text: '2 * 3 * 4' }]);
});

test('unclosed emphasis markers stay literal text', () => {
  assert.deepEqual(parseInlineMarkdown('**unclosed'), [{ type: 'text', text: '**unclosed' }]);
  assert.deepEqual(parseInlineMarkdown('just `code'), [{ type: 'text', text: 'just `code' }]);
});

test('fenced code blocks keep the language label and the raw body', () => {
  const source = ['```ts', 'const a = 1;', 'const b = 2;', '```', '', '```', 'plain **text**', '```'].join(
    '\n',
  );
  assert.deepEqual(parseMarkdown(source), [
    { type: 'code', language: 'ts', code: 'const a = 1;\nconst b = 2;' },
    { type: 'code', language: '', code: 'plain **text**' },
  ]);
});

test('the fence language is the first info token', () => {
  assert.deepEqual(parseMarkdown('```go title=demo\nfmt.Println("hi")\n```'), [
    { type: 'code', language: 'go', code: 'fmt.Println("hi")' },
  ]);
});

test('an unclosed fence consumes the remaining lines as code', () => {
  assert.deepEqual(parseMarkdown('```\nraw\nmore'), [
    { type: 'code', language: '', code: 'raw\nmore' },
  ]);
});

test('unordered lists group contiguous items', () => {
  const blocks = parseMarkdown('- one\n- two\n\n1. first\n2. second');
  assert.deepEqual(blocks, [
    {
      type: 'list',
      ordered: false,
      start: 1,
      items: [[{ type: 'text', text: 'one' }], [{ type: 'text', text: 'two' }]],
    },
    {
      type: 'list',
      ordered: true,
      start: 1,
      items: [[{ type: 'text', text: 'first' }], [{ type: 'text', text: 'second' }]],
    },
  ]);
});

test('an ordered list honours its start number', () => {
  const blocks = parseMarkdown('3. third\n4. fourth');
  assert.deepEqual(blocks, [
    {
      type: 'list',
      ordered: true,
      start: 3,
      items: [[{ type: 'text', text: 'third' }], [{ type: 'text', text: 'fourth' }]],
    },
  ]);
});

test('list items parse inline markup', () => {
  const blocks = parseMarkdown('- use `pip serve`');
  assert.deepEqual(blocks, [
    {
      type: 'list',
      ordered: false,
      start: 1,
      items: [[{ type: 'text', text: 'use ' }, { type: 'code', text: 'pip serve' }]],
    },
  ]);
});

test('a safe link parses into a link node with its href', () => {
  const blocks = parseMarkdown('see [the docs](https://example.com/a) now');
  assert.deepEqual(blocks, [
    {
      type: 'paragraph',
      children: [
        { type: 'text', text: 'see ' },
        {
          type: 'link',
          href: 'https://example.com/a',
          children: [{ type: 'text', text: 'the docs' }],
        },
        { type: 'text', text: ' now' },
      ],
    },
  ]);
});

test('an unsafe link scheme never becomes a link node', () => {
  for (const source of ['[x](javascript:alert)', '[d](data:text/html,hi)', '[v](vbscript:x)']) {
    const nodes = parseInlineMarkdown(source);
    assert.equal(
      nodes.some((node) => node.type === 'link'),
      false,
      `unsafe link ${JSON.stringify(source)} must never become a link`,
    );
    assert.deepEqual(nodes, [{ type: 'text', text: source }]);
  }
});

test('isSafeHref allows http, https, mailto and relative targets only', () => {
  for (const safe of ['https://example.com', 'http://127.0.0.1:8798/x', 'mailto:a@b.co', '/path', '#anchor', './x']) {
    assert.equal(isSafeHref(safe), true, `${safe} must be allowed`);
  }
  for (const unsafe of ['javascript:alert(1)', 'data:text/html,x', 'vbscript:x', '', ' java script:x']) {
    assert.equal(isSafeHref(unsafe), false, `${unsafe} must be rejected`);
  }
});

test('soft line breaks inside a paragraph become break nodes', () => {
  assert.deepEqual(parseMarkdown('first line\nsecond line'), [
    {
      type: 'paragraph',
      children: [
        { type: 'text', text: 'first line' },
        { type: 'break' },
        { type: 'text', text: 'second line' },
      ],
    },
  ]);
});

test('raw HTML-looking model output stays a literal text node', () => {
  const blocks = parseMarkdown('<script>alert(1)</script>');
  assert.deepEqual(blocks, [
    { type: 'paragraph', children: [{ type: 'text', text: '<script>alert(1)</script>' }] },
  ]);
});
