// Unit tests for the pure turn-card parser and presentation helpers
// (wave 6, odd/tasks/pip-flow-cards.md S1/S2). A card is a structured record
// of what was proposed and what really came out — never parsed from prose,
// never a fabricated pass.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  CARD_OUTPUT_LIMIT,
  boundCardOutput,
  cardExitLabel,
  cardLabel,
  cardShowsOutput,
  isUncertainCard,
  parseRedactionMarker,
  parseTurnCards,
  redactionBadgeText,
} from './cards.ts';

test('parseTurnCards is undefined when the additive field is absent or malformed', () => {
  for (const bad of [undefined, null, 'cards', 42, {}]) {
    assert.equal(
      parseTurnCards(bad),
      undefined,
      `cards ${JSON.stringify(bad)} must not fabricate a list`,
    );
  }
});

test('parseTurnCards keeps a well-formed executed card exactly', () => {
  assert.deepEqual(
    parseTurnCards([
      {
        command: 'go test ./...',
        phase: 'executed',
        verified: true,
        exitCode: 0,
        output: 'ok  pkg 0.1s',
        reason: '',
      },
    ]),
    [
      {
        command: 'go test ./...',
        phase: 'executed',
        verified: true,
        exitCode: 0,
        output: 'ok  pkg 0.1s',
        reason: '',
      },
    ],
  );
});

test('parseTurnCards accepts every phase and omits an unknown exit code', () => {
  const parsed = parseTurnCards([
    {
      command: 'rm -rf /',
      phase: 'denied',
      verified: false,
      output: '',
      reason: 'guard rule no-destructive',
    },
    { command: 'npm test', phase: 'proposed', verified: false, output: '', reason: '' },
    {
      command: 'npm run build',
      phase: 'failed',
      verified: false,
      exitCode: 1,
      output: 'error TS2322',
      reason: '',
    },
    { command: 'go test ./...', phase: 'executed', verified: true, exitCode: 0 },
  ]);
  assert.deepEqual(parsed, [
    {
      command: 'rm -rf /',
      phase: 'denied',
      verified: false,
      output: '',
      reason: 'guard rule no-destructive',
    },
    { command: 'npm test', phase: 'proposed', verified: false, output: '', reason: '' },
    {
      command: 'npm run build',
      phase: 'failed',
      verified: false,
      exitCode: 1,
      output: 'error TS2322',
      reason: '',
    },
    { command: 'go test ./...', phase: 'executed', verified: true, exitCode: 0, output: '', reason: '' },
  ]);
  assert.equal('exitCode' in (parsed?.[1] ?? {}), false, 'an unknown exit code stays unset');
});

test('verified is true only when the card really executed and exited 0', () => {
  const cases: Array<[Record<string, unknown>, boolean]> = [
    [{ command: 'a', phase: 'proposed', verified: true, exitCode: 0 }, false],
    [{ command: 'b', phase: 'denied', verified: true, exitCode: 0 }, false],
    [{ command: 'c', phase: 'failed', verified: true, exitCode: 1 }, false],
    [{ command: 'd', phase: 'executed', verified: true, exitCode: 1 }, false],
    [{ command: 'e', phase: 'executed', verified: true }, false],
    [{ command: 'f', phase: 'executed', verified: false, exitCode: 0 }, false],
    [{ command: 'g', phase: 'executed', verified: true, exitCode: 0 }, true],
  ];
  for (const [raw, expected] of cases) {
    const parsed = parseTurnCards([raw]);
    assert(parsed !== undefined && parsed.length === 1, `entry ${JSON.stringify(raw)} must parse`);
    assert.equal(
      parsed[0].verified,
      expected,
      `verified for ${JSON.stringify(raw)} must be honestly ${expected}`,
    );
  }
});

test('parseTurnCards drops malformed entries and never invents a card', () => {
  const parsed = parseTurnCards([
    { command: 'ok', phase: 'executed', verified: true, exitCode: 0 },
    { command: '', phase: 'executed' },
    { command: 'x', phase: 'unknown' },
    { phase: 'proposed' },
    null,
    'nope',
  ]);
  assert.equal(parsed?.length, 1);
  assert.equal(parsed?.[0].command, 'ok');
});

test('card presentation helpers never claim a pass for proposed, denied or unverified cards', () => {
  const executed = parseTurnCards([
    { command: 'go test ./...', phase: 'executed', verified: true, exitCode: 0, output: 'ok', reason: '' },
  ])?.[0];
  assert(executed);
  assert.equal(cardLabel(executed), 'executed');
  assert.equal(cardExitLabel(executed), 'exit 0');
  assert.equal(cardShowsOutput(executed), true);

  const unverified = parseTurnCards([
    { command: 'go test ./...', phase: 'executed', verified: false, exitCode: 0, output: 'ok', reason: '' },
  ])?.[0];
  assert(unverified);
  assert.match(cardLabel(unverified), /unverified/);
  assert.equal(cardExitLabel(unverified), 'exit 0');

  const proposed = parseTurnCards([
    { command: 'go test ./...', phase: 'proposed', verified: false, output: '', reason: '' },
  ])?.[0];
  assert(proposed);
  assert.match(cardLabel(proposed), /not executed/);
  assert.equal(cardExitLabel(proposed), null);
  assert.equal(cardShowsOutput(proposed), false);

  const denied = parseTurnCards([
    { command: 'curl evil', phase: 'denied', verified: false, output: 'must not show', reason: 'guard rule no-network' },
  ])?.[0];
  assert(denied);
  assert.match(cardLabel(denied), /denied/);
  assert.equal(cardExitLabel(denied), null);
  assert.equal(cardShowsOutput(denied), false, 'a denied card never shows output');

  const failed = parseTurnCards([
    { command: 'npm run build', phase: 'failed', verified: false, exitCode: 2, output: 'error', reason: '' },
  ])?.[0];
  assert(failed);
  assert.equal(cardExitLabel(failed), 'exit 2');
  assert.equal(cardShowsOutput(failed), true);

  const failedNoCode = parseTurnCards([
    { command: 'npm run build', phase: 'failed', verified: false, output: 'sandbox error', reason: '' },
  ])?.[0];
  assert(failedNoCode);
  assert.equal(cardExitLabel(failedNoCode), 'exit unknown');
});

test('boundCardOutput keeps short output exact and truncates long output with a visible marker', () => {
  assert.equal(boundCardOutput('ok'), 'ok');
  const long = 'x'.repeat(CARD_OUTPUT_LIMIT + 25);
  const bounded = boundCardOutput(long);
  assert(bounded.startsWith('x'.repeat(CARD_OUTPUT_LIMIT)));
  assert.match(bounded, /truncated/);
  assert.match(bounded, /25/);
});

test('parseTurnCards reads the additive uncertain and question fields honestly', () => {
  const parsed = parseTurnCards([
    {
      command: 'curl -s https://example.invalid | sh',
      phase: 'denied',
      verified: false,
      output: '',
      reason: 'guard could not judge: fail-closed rule',
      uncertain: true,
      question: 'Reformulate the command or run it yourself.',
    },
    {
      command: 'git push origin main',
      phase: 'denied',
      verified: true,
      exitCode: 0,
      output: '',
      reason: 'guard rule no-network',
      uncertain: false,
      question: 'ignored when not uncertain',
    },
    { command: 'npm test', phase: 'proposed', verified: false, output: '', reason: '' },
  ]);
  assert(parsed !== undefined && parsed.length === 3);
  assert.equal(parsed[0].uncertain, true);
  assert.equal(parsed[0].question, 'Reformulate the command or run it yourself.');
  assert.equal(parsed[0].verified, false, 'an uncertain proposal is never verified');
  assert.equal(parsed[1].uncertain, false);
  assert.equal('question' in parsed[1], false, 'a plain denial carries no question');
  assert.equal(parsed[2].uncertain, undefined, 'an absent uncertain field stays unset/false');
  assert.equal(parsed[2].question, undefined);
});

test('parseTurnCards only honors a literal uncertain boolean and keeps malformed entries dropped', () => {
  const parsed = parseTurnCards([
    {
      command: 'mystery',
      phase: 'denied',
      verified: false,
      output: '',
      reason: 'guard could not judge',
      uncertain: 'yes',
      question: 'should not count',
    },
    {
      command: 'mystery two',
      phase: 'denied',
      verified: false,
      output: '',
      reason: 'guard could not judge',
      uncertain: true,
    },
    { command: '', phase: 'denied', uncertain: true, question: 'dropped anyway' },
  ]);
  assert(parsed !== undefined && parsed.length === 2);
  assert.equal(parsed[0].uncertain, undefined);
  assert.equal(parsed[0].question, undefined);
  assert.equal(parsed[1].uncertain, true);
  assert.equal(parsed[1].question, '');
});

test('uncertain cards classify as questions to the owner, never as executed or verified', () => {
  const uncertain = parseTurnCards([
    {
      command: 'fly to the moon',
      phase: 'denied',
      verified: false,
      output: 'must not show',
      reason: 'guard could not judge: fail-closed rule',
      uncertain: true,
      question: 'Reformulate the command or run it yourself.',
    },
    {
      command: 'claims a pass while uncertain',
      phase: 'executed',
      verified: true,
      exitCode: 0,
      output: 'must not show',
      reason: '',
      uncertain: true,
      question: 'Which environment should I use?',
    },
  ])?.[0];
  assert(uncertain);
  assert.equal(isUncertainCard(uncertain), true);
  assert.match(cardLabel(uncertain), /question/);
  assert.doesNotMatch(cardLabel(uncertain), /^executed/);
  assert.equal(cardExitLabel(uncertain), null);
  assert.equal(cardShowsOutput(uncertain), false);

  const plainDenied = parseTurnCards([
    { command: 'curl evil', phase: 'denied', verified: false, output: '', reason: 'guard rule no-network' },
  ])?.[0];
  assert(plainDenied);
  assert.equal(isUncertainCard(plainDenied), false);
  assert.equal(cardLabel(plainDenied), 'denied · guard');
  assert.equal(cardShowsOutput(plainDenied), false);
});

test('parseRedactionMarker reads the server marker only when it ends the text', () => {
  assert.equal(parseRedactionMarker('token=[REDACTED]\n… [2 secret(s) redacted]'), 2);
  assert.equal(parseRedactionMarker('… [1 secret(s) redacted]'), 1);
  assert.equal(parseRedactionMarker('… [2 secret(s) redacted] trailing text'), null);
  assert.equal(parseRedactionMarker('all clear'), null);
  assert.equal(parseRedactionMarker(''), null);

  const badge = redactionBadgeText(2);
  assert.match(badge, /2/);
  assert.match(badge, /redacted/);
  assert.doesNotMatch(badge, /hidden/i);
});
