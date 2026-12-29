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
 * The mascot hit test is a Slice A heuristic: the app camera is fixed and the
 * ball is centred, filling the middle of the viewport, so a generous central
 * rectangle approximates "over the mascot". Slice B should replace it with
 * real scene raycasting (R3F pointer events -> ipc).
 */
const { ipcRenderer } = require('electron');

// Fraction of the window the mascot occupies (tunable; see header note).
const MASCOT_HIT = { left: 0.15, right: 0.85, top: 0.2, bottom: 0.98 };

// DOM UI that must stay clickable outside the mascot rectangle: the gadget
// pills, the prompt shell and its input/buttons.
const UI_SELECTOR = 'button, input, .prompt-shell, .stt-pill, .tts-gadget, .copy-gadget';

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

function overMascot(event) {
  const width = window.innerWidth;
  const height = window.innerHeight;
  return (
    event.clientX >= width * MASCOT_HIT.left &&
    event.clientX <= width * MASCOT_HIT.right &&
    event.clientY >= height * MASCOT_HIT.top &&
    event.clientY <= height * MASCOT_HIT.bottom
  );
}

function overUi(event) {
  return event.target instanceof Element && event.target.closest(UI_SELECTOR) !== null;
}

document.addEventListener('mousemove', (event) => {
  const interactive = overUi(event) || overMascot(event);
  if (interactive !== cursorInteractive) {
    cursorInteractive = interactive;
    ipcRenderer.send('pet:cursor', interactive);
  }
});

// 3. Drag-to-move: a left press on the mascot drags the window (screen-space
// deltas; main.cjs moves it). A press without movement still reaches the
// mascot, so the eye press that opens the prompt shell keeps working.
let dragging = false;

document.addEventListener('mousedown', (event) => {
  if (event.button !== 0 || !overMascot(event) || overUi(event)) return;
  dragging = true;
  ipcRenderer.send('pet:drag', { type: 'start', x: event.screenX, y: event.screenY });
});

document.addEventListener('mousemove', (event) => {
  if (!dragging) return;
  ipcRenderer.send('pet:drag', { type: 'move', x: event.screenX, y: event.screenY });
});

document.addEventListener('mouseup', () => {
  if (!dragging) return;
  dragging = false;
  ipcRenderer.send('pet:drag', { type: 'end' });
});