/**
 * The voice send command (E1-e, product decision user 2026-12-26).
 *
 * The STT transcript lands in the prompt panel (not auto-send), BUT a spoken
 * send command («en panel, pero si digo enviar, pues se envia») sends the
 * panel's content instead of just landing it. This module owns the pure
 * decisions — whether a transcript is a send command, and what text a send
 * command should send — with NO DOM, NO fetch and NO mic, so every branch is
 * testable in isolation. The App wiring dispatches the results; a failed
 * STT/resolution surfaces honestly and "nothing to send" is never a fake
 * send.
 *
 * Detection is deliberately conservative: the normalised transcript must
 * EXACTLY match one of the known send phrases. A prompt that merely mentions
 * sending («enviar el informe al cliente») is an ordinary transcript and
 * lands in the panel — it is never sent on the user's behalf.
 */

/**
 * The known send-command phrases, normalised (lowercase, accent-free,
 * punctuation-free, single-spaced). Spanish first (the user's language),
 * with the common English equivalents. Exact match only — see module doc.
 */
export const VOICE_SEND_COMMANDS: readonly string[] = [
  'enviar',
  'envialo',
  'envialo por favor',
  'mandalo',
  'mandalo por favor',
  'enviar prompt',
  'envia el prompt',
  'send',
  'send it',
  'please send',
];

/**
 * Normalise a spoken transcript for send-command matching: lowercase,
 * accents stripped (envíalo → envialo), punctuation replaced by spaces and
 * whitespace collapsed, so «Enviar!» and «enviar» match the same phrase.
 */
function normalise(text: string): string {
  return text
    .toLowerCase()
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .replace(/[.,!?;:¿?¡!"'`]+/g, ' ')
    .replace(/\s+/g, ' ')
    .trim();
}

/**
 * Report whether a spoken transcript is a send command: the normalised
 * transcript exactly matches one of the known send phrases. Anything else —
 * including a prompt that merely mentions sending — is an ordinary
 * transcript that lands in the panel.
 */
export function isSendCommand(text: string): boolean {
  return VOICE_SEND_COMMANDS.includes(normalise(text));
}

/**
 * Resolve the text a voice send command should send. With the panel open it
 * sends the panel's own draft (what the user sees); with the panel closed it
 * sends the current session's draft (the prompt typed earlier, kept by the
 * store). Returns null when there is nothing to send — the caller surfaces
 * that honestly, never a fake send.
 */
export function resolveVoiceSendText(
  panelOpen: boolean,
  panelDraft: string,
  sessionDraft: string,
): string | null {
  const text = panelOpen ? panelDraft : sessionDraft;
  return text.trim().length > 0 ? text.trim() : null;
}