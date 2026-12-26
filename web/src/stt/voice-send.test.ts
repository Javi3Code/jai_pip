// Unit tests for the pure voice send-command detection (E1-e).
// Product decision (user, 2026-12-26): the STT transcript lands in the prompt
// panel (not auto-send), BUT a spoken send command ("enviar") sends the
// panel's content instead of just landing it. Pure state — no DOM, no fetch,
// no mic. Honesty: "nothing to send" resolves to null, never a fake send.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { isSendCommand, resolveVoiceSendText } from './voice-send.ts';

test('"enviar" is a send command', () => {
  assert.equal(isSendCommand('enviar'), true);
});

test('send-command detection is case/punctuation/whitespace tolerant', () => {
  for (const variant of ['Enviar', 'ENVIAR', 'enviar.', 'enviar!', 'enviar?', '  enviar  ', 'enviar, ']) {
    assert.equal(isSendCommand(variant), true, `${JSON.stringify(variant)} must be a send command`);
  }
});

test('the spoken send phrases send (accent-tolerant)', () => {
  for (const phrase of [
    'enviar',
    'envíalo',
    'envialo',
    'envialo por favor',
    'mándalo',
    'mandalo',
    'enviar prompt',
    'envia el prompt',
    'send',
    'send it',
    'please send',
  ]) {
    assert.equal(isSendCommand(phrase), true, `${JSON.stringify(phrase)} must be a send command`);
  }
});

test('ordinary transcripts are NOT send commands (they land in the panel)', () => {
  for (const text of [
    '',
    'hola',
    'enviar el informe al cliente',
    'no enviar todavía',
    'send me the report',
    'enviando el prompt',
    'por favor',
  ]) {
    assert.equal(isSendCommand(text), false, `${JSON.stringify(text)} must not be a send command`);
  }
});

test('an open panel sends its own draft', () => {
  assert.equal(resolveVoiceSendText(true, 'fix the build', 'old draft'), 'fix the build');
});

test('a closed panel sends the session draft', () => {
  assert.equal(resolveVoiceSendText(false, '', 'fix the build'), 'fix the build');
});

test('nothing to send is null — never a fake send', () => {
  assert.equal(resolveVoiceSendText(true, '', ''), null);
  assert.equal(resolveVoiceSendText(true, '   ', 'x'), null, 'a blank open panel sends nothing');
  assert.equal(resolveVoiceSendText(false, '', ''), null);
  assert.equal(resolveVoiceSendText(false, '', '  '), null);
});