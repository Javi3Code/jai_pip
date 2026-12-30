/**
 * The Electron desktop-pet bridge answer shape (S3).
 *
 * The pet page loads over file:// and `pip serve` sends no CORS header, so
 * every pet request crosses the Electron main process instead of the network
 * from the page: preload.cjs exposes `window.pipPet.*` and main.cjs answers
 * them by doing the HTTP against the configured pip serve base URL. One
 * bridge answer is either `{reached: true, status, body}` when the server
 * answered (`body` is the parsed JSON, null when it was not JSON), or
 * `{reached: false, url, detail}` when nothing was listening / the request
 * failed before any answer. Never a fabricated middle ground.
 */
export type PetBridgeResult =
  | { reached: true; status: number; body: unknown }
  | { reached: false; url: string; detail: string };
