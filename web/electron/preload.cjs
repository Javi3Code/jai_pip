/**
 * PIP desktop-pet shell — renderer preload.
 *
 * Two jobs:
 *  1. Mark the page as desktop-pet mode: `data-desktop-pet` on <html>, read
 *     by index.css and mascot/Stage.tsx to drop the opaque dark stage so the
 *     transparent window shows the desktop through (S2). In a plain browser
 *     the attribute is absent and the app renders exactly as before.
 *  2. Drive click-through: main.cjs starts the window ignoring mouse events
 *     (desktop stays interactive). While the pointer is over the mascot or
 *     its UI, the preload reports it and main re-enables events so the pet
 *     receives hover, clicks and the drag-to-move gesture.
 *
 * The renderer ray-tests the visible scene on window capture, before our
 * document listeners. Only a boolean crosses the isolated DOM boundary.
 *
 * The prompt bridge (S3): the pet page loads over file:// and `pip serve`
 * sends no CORS header, so the prompt cannot go same-origin like the browser
 * stage's. `window.pipPet.prompt` hands the payload to main.cjs, which does
 * the HTTP against the configured pip serve base URL (env PIP_SERVE_URL,
 * default http://127.0.0.1:8798) from the main process — no Node in the
 * page, no new dependency, no CORS surface added to the Go server.
 */
const { contextBridge, ipcRenderer } = require('electron');
const UI_SELECTOR = 'button, input, textarea, .prompt-panel, .chat-log, .session-selector, .model-panel, .progression-details';

// 1. Desktop-pet mode flag.
// A sandboxed preload may run before <html> exists. The interactive state
// precedes deferred module evaluation, unlike DOMContentLoaded.
function markDesktop() {
  document.documentElement.setAttribute('data-desktop-pet', 'true');
}
if (document.documentElement) markDesktop();
else document.addEventListener('readystatechange', markDesktop, { once: true });

// 2. Click-through toggle: report the cursor state only when it changes.
let cursorInteractive = null;

const hover = new URLSearchParams(location.search).get('pip-controls') !== 'visor';
let revealTimer, hideTimer;
function overMascot() {
  return document.documentElement.hasAttribute('data-pet-hit');
}

function overUi(event) {
  return event.target instanceof Element && event.target.closest(UI_SELECTOR) !== null;
}

function track(interactive) {
  if (interactive === cursorInteractive) return;
  cursorInteractive = interactive;
  ipcRenderer.send('pet:cursor', interactive);
  if (!hover) return;
  clearTimeout(revealTimer);
  clearTimeout(hideTimer);
  if (interactive) {
    // Don't flash the rack when crossing the desktop.
    revealTimer = setTimeout(() => document.documentElement.setAttribute('data-pet-near', ''), 180);
  } else {
    // Bridge the transparent gutter between the mascot and its controls.
    hideTimer = setTimeout(() => document.documentElement.removeAttribute('data-pet-near'), 600);
  }
}

document.addEventListener('mousemove', (e) => track(dragging || overUi(e) || overMascot()));
document.addEventListener('mouseleave', () => { if (!dragging) track(false); });
window.addEventListener('blur', () => {
  if (dragging) ipcRenderer.send('pet:drag', { type: 'end' });
  dragging = false;
  track(false);
});

// 3. Drag-to-move: a left press on the mascot drags the window (screen-space
// deltas; main.cjs moves it). A press without movement still reaches the
// mascot, so the eye press that opens the prompt shell keeps working.
let dragging = false;

document.addEventListener('mousedown', (event) => {
  if (event.button !== 0 || !overMascot() || overUi(event)) return;
  dragging = true;
  ipcRenderer.send('pet:drag', { type: 'start', x: event.screenX, y: event.screenY });
});

document.addEventListener('mousemove', (event) => {
  if (!dragging) return;
  ipcRenderer.send('pet:drag', { type: 'move', x: event.screenX, y: event.screenY });
});

document.addEventListener('mouseup', (e) => {
  if (!dragging) return;
  dragging = false;
  ipcRenderer.send('pet:drag', { type: 'end' });
  track(overUi(e) || overMascot());
});

// 4. Quit bridge (S2): the pet-mode quit control on the ball's lower body
// calls this; main.cjs turns pet:quit into app.quit() — the pet closes
// completely. Exposed through the isolated bridge only: no Node in the page.
// 5. Prompt bridge (S3): the prompt shell submits through this — main.cjs's
// 'pet:prompt' handler POSTs the payload to the configured pip serve base
// URL (env PIP_SERVE_URL, default http://127.0.0.1:8798) from the main
// process; the answer crosses back as plain data. The browser stage never
// renders the pet UI, so the bridge is never needed there.
// 6. Transcript, model and session bridges (S1/S2, wave 6): the pet
// window's chat populates from GET /api/transcript, the model gadget reads
// GET /api/models and POSTs /api/model and the step ledger / presence
// snapshot read GET /api/sessions — all through the main process for the
// same file:// / no-CORS reason. Every answer crosses back as the plain
// `{reached, status, body}` shape the renderer normalises honestly.
// 7. Zampa resize bridge (S2): the renderer steps the pet window's size for
// the "zampa" eating effect (validated in main.cjs: begin/step/end around
// the mouth anchor, one effect at a time, restore never fighting the user).
// The browser stage has no bridge and uses a CSS transform scale instead.
contextBridge.exposeInMainWorld('pipPet', {
  quit: () => ipcRenderer.send('pet:quit'),
  prompt: (payload) => ipcRenderer.invoke('pet:prompt', payload),
  transcript: (payload) => ipcRenderer.invoke('pet:transcript', payload),
  models: () => ipcRenderer.invoke('pet:models'),
  selectModel: (payload) => ipcRenderer.invoke('pet:model', payload),
  sessions: () => ipcRenderer.invoke('pet:sessions'),
  resize: (payload) => ipcRenderer.invoke('pet:resize', payload),
});