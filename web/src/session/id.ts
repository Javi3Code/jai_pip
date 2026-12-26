/**
 * Client-side session id guard and minter (B3).
 *
 * The UI mints and holds session ids; the server validates them too (the
 * store's path-traversal guard, internal/session validSessionID). This module
 * mirrors that guard on the client so a known-invalid id is never adopted or
 * sent: non-empty, a single path component, and not "." or "..".
 */

/**
 * Report whether `id` can name a session: non-empty, contains no path
 * separator (either flavour), and is not "." or "..". The client mirror of
 * the server's `validSessionID` — the server remains the authority, but the
 * UI never adopts or sends an id it already knows is invalid.
 */
export function isValidSessionId(id: string): boolean {
  if (id === '' || id === '.' || id === '..') return false;
  if (id.includes('/') || id.includes('\\')) return false;
  return true;
}

/**
 * Mint a fresh client-side session id. The default generator is
 * `crypto.randomUUID` (available in the browser and in Node >= 19); tests and
 * deterministic callers may inject their own generator. The result is NOT
 * validated here — the adoption boundary (`resolveNewSession`) runs the
 * guard, so an injected generator can never smuggle an invalid id in.
 */
export function mintSessionId(makeId: () => string = () => crypto.randomUUID()): string {
  return makeId();
}