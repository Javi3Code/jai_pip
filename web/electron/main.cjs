/**
 * PIP desktop-pet shell — Electron main process.
 *
 * Creates the pet window: frameless, transparent, always-on-top, no taskbar
 * entry and no shadow (a shadow box would defeat the transparency). It floats
 * over the desktop at the bottom-right of the primary display's work area;
 * only the mascot and its UI are visible — the rest of the window is
 * transparent and click-through (the cursor toggle lives in preload.cjs).
 *
 * Dev:  `npm run electron:dev` (electron/dev.mjs) starts Vite and sets
 *       VITE_DEV_SERVER_URL; the window loads the dev server.
 * Prod: `npm run electron:build` builds web/dist and loads dist/index.html.
 *
 * Desktop-pet mode is signalled to the renderer by preload.cjs, which sets
 * `data-desktop-pet` on <html>; index.css and mascot/Stage.tsx read it to
 * drop the opaque dark stage so the desktop shows through (S2).
 *
 * The pet's prompt (S3): the renderer cannot POST same-origin (the page
 * loads over file://) and `pip serve` sends no CORS header, so a file://
 * page cannot reach the Go server directly. The prompt is therefore routed
 * through this main process: preload.cjs exposes `window.pipPet.prompt`,
 * and the 'pet:prompt' handler below does the HTTP with Node's http/https
 * (no new dependency, and no CORS surface is added to the Go server). The
 * base URL is `http://127.0.0.1:8798` by default — pip serve's default
 * listen address — configurable through the shell with env PIP_SERVE_URL
 * (an http(s) URL; an unusable value falls back to the default). When
 * nothing listens there the renderer states it honestly (naming the URL and
 * that `pip serve` is not running) and the pet keeps its rest face: the
 * error face belongs to a failure the server really answered with.
 */
const { app, BrowserWindow, globalShortcut, ipcMain, screen } = require('electron');
const path = require('node:path');
const { pathToFileURL } = require('node:url');
const { request: httpRequest } = require('node:http');
const { request: httpsRequest } = require('node:https');
// Pure resize controller for the "zampa" eating effect (S2): validated
// payloads, one effect at a time and a restore that never fights a user
// move or resize (unit-tested in src/surface/petResize.test.ts).
const { createResizeController } = require('./petResize.cjs');

// Pet window size in px. The mascot's apparent size is fixed by the app
// camera (fov/distance in App.tsx), so this only sets how much transparent
// margin surrounds the pet. Desktop-pet mode (S1): the renderer doubles the
// camera distance, so the ball measures half its browser on-screen size and
// this window mostly sets the transparent margin around it.
const PET_WIDTH = 520;
const PET_HEIGHT = 480;
const SCREEN_MARGIN = 24;

// Quit shortcut — global, so it works even when the pet is not focused.
const QUIT_ACCELERATOR = 'CommandOrControl+Shift+Q';

// The pip serve base URL the pet's prompt reaches (S3): pip serve's default
// listen address, overridable through the shell with env PIP_SERVE_URL.
const DEFAULT_SERVE_URL = 'http://127.0.0.1:8798';

/**
 * Resolve the configured pip serve base URL: env PIP_SERVE_URL when it is a
 * usable http(s) URL, else the default. Read per request, so a relaunch-free
 * reconfiguration works and an unusable value falls back to the default
 * instead of sending a request that can never succeed.
 */
function resolveServeUrl() {
  const declared = String(process.env.PIP_SERVE_URL || '').trim();
  if (!declared) return DEFAULT_SERVE_URL;
  try {
    const url = new URL(declared);
    if (url.protocol !== 'http:' && url.protocol !== 'https:') return DEFAULT_SERVE_URL;
  } catch {
    return DEFAULT_SERVE_URL;
  }
  return declared.replace(/\/+$/, '');
}

/**
 * POST one prompt to the configured pip serve base URL with Node's
 * http/https from the main process (S3). Answers the renderer's frozen
 * bridge shape: `{reached: true, status, body}` when the server answered
 * (`body` is the parsed JSON, null when the body was not JSON), or
 * `{reached: false, url, detail}` when nothing was listening / the request
 * failed before any answer — the renderer turns that into the honest
 * "pip serve is not running" state, never a raw transport failure and never
 * a silent hang (a refused connection fails at once).
 */
/**
 * Send one request to the configured pip serve base URL with Node's
 * http/https from the main process (S3). Answers the renderer's frozen
 * bridge shape: `{reached: true, status, body}` when the server answered
 * (`body` is the parsed JSON, null when the body was not JSON), or
 * `{reached: false, url, detail}` when nothing was listening / the request
 * failed before any answer — the renderer turns that into the honest
 * "pip serve is not running" state, never a raw transport failure and never
 * a silent hang (a refused connection fails at once). Shared by every pet
 * bridge: prompt (POST /api/prompt), transcript (GET /api/transcript),
 * model catalogue (GET /api/models) and model selection (POST /api/model).
 */
function requestServe({ method, path, payload }, serveUrl) {
  const body = payload === undefined ? null : JSON.stringify(payload);
  return new Promise((resolve) => {
    const offline = (err) =>
      resolve({
        reached: false,
        url: serveUrl,
        detail: err instanceof Error ? err.message : String(err),
      });
    let target;
    let request;
    try {
      target = new URL(path, serveUrl);
      request = target.protocol === 'https:' ? httpsRequest : httpRequest;
    } catch (err) {
      offline(err);
      return;
    }
    const headers = {};
    if (body !== null) {
      headers['Content-Type'] = 'application/json';
      headers['Content-Length'] = Buffer.byteLength(body);
    }
    let req;
    try {
      req = request(target, { method, headers }, (res) => {
        let data = '';
        res.setEncoding('utf8');
        res.on('data', (chunk) => {
          data += chunk;
        });
        res.on('end', () => {
          let parsed = null;
          try {
            parsed = JSON.parse(data);
          } catch {
            // Not JSON: the renderer reports the invalid body honestly.
          }
          resolve({ reached: true, status: res.statusCode, body: parsed });
        });
      });
    } catch (err) {
      offline(err);
      return;
    }
    req.on('error', offline);
    if (body !== null) req.end(body);
    else req.end();
  });
}

/** POST one prompt to pip serve (the pet's prompt bridge, S3). */
function requestServePrompt(payload, serveUrl) {
  return requestServe({ method: 'POST', path: '/api/prompt', payload }, serveUrl);
}

/** @type {BrowserWindow | null} */
let petWindow = null;
/** Drag-to-move state: screen-space anchor + window position at press. */
let dragState = null;

// The zampa resize controller over the live pet window (S2): the renderer
// steps the window's size around the mascot's mouth and restores it after.
const petResize = createResizeController({
  getBounds: () => {
    if (!petWindow || petWindow.isDestroyed()) {
      throw new Error('the pet window is not available');
    }
    return petWindow.getBounds();
  },
  setBounds: (bounds) => {
    if (!petWindow || petWindow.isDestroyed()) {
      throw new Error('the pet window is not available');
    }
    petWindow.setBounds(bounds);
  },
});

function createPetWindow() {
  const work = screen.getPrimaryDisplay().workArea;
  petWindow = new BrowserWindow({
    width: PET_WIDTH,
    height: PET_HEIGHT,
    x: work.x + work.width - PET_WIDTH - SCREEN_MARGIN,
    y: work.y + work.height - PET_HEIGHT - SCREEN_MARGIN,
    transparent: true,
    frame: false,
    alwaysOnTop: true,
    skipTaskbar: true,
    hasShadow: false,
    resizable: false,
    movable: true, // repositioned via the drag IPC below
    fullscreenable: false,
    backgroundColor: '#00000000',
    webPreferences: {
      preload: path.join(__dirname, 'preload.cjs'),
      contextIsolation: true,
    },
  });

  // Click-through by default: mouse events pass through the transparent
  // window so the desktop stays interactive. `forward: true` keeps mouse-move
  // events flowing to the page so preload.cjs can detect when the pointer is
  // over the mascot/UI and re-enable events (see the 'pet:cursor' handler).
  petWindow.setIgnoreMouseEvents(true, { forward: true });

  // Load marker: fires once the renderer has painted its first frame, so a
  // log line proves the app loaded (not just that the process is alive).
  petWindow.once('ready-to-show', () => {
    console.log('pet window ready');
  });

  const devServerUrl = process.env.VITE_DEV_SERVER_URL;
  if (devServerUrl) {
    void petWindow.loadURL(devServerUrl);
  } else {
    const url = pathToFileURL(path.join(__dirname, '..', 'dist', 'index.html'));
    // Keep the quieter alternative available without storing a preference.
    if (process.argv.includes('--pip-controls=visor')) url.searchParams.set('pip-controls', 'visor');
    void petWindow.loadURL(url.href);
  }

  petWindow.on('closed', () => {
    petWindow = null;
    dragState = null;
  });
}

// The pet's prompt bridge (S3): the renderer's prompt shell reaches pip
// serve through here. The handler validates the payload (an invalid one is
// an honest rejection, never a fabricated run) and does the HTTP against the
// configured base URL — see requestServePrompt above.
ipcMain.handle('pet:prompt', (event, payload) => {
  if (
    payload === null ||
    typeof payload !== 'object' ||
    typeof payload.prompt !== 'string' ||
    payload.prompt.trim().length === 0
  ) {
    return Promise.reject(new Error('pet:prompt expects {"prompt": "<text>"}'));
  }
  if (payload.session !== undefined && typeof payload.session !== 'string') {
    return Promise.reject(new Error('pet:prompt "session" must be a string'));
  }
  const forwarded = { prompt: payload.prompt };
  if (payload.session !== undefined) forwarded.session = payload.session;
  return requestServePrompt(forwarded, resolveServeUrl());
});

// The transcript bridge (S1): the pet window's chat populates from
// GET /api/transcript?session=<id> through this handler (preload
// `pipPet.transcript`). An invalid payload is an honest rejection, never a
// fabricated conversation.
ipcMain.handle('pet:transcript', (event, payload) => {
  if (
    payload === null ||
    typeof payload !== 'object' ||
    typeof payload.session !== 'string' ||
    payload.session.trim().length === 0
  ) {
    return Promise.reject(new Error('pet:transcript expects {"session": "<id>"}'));
  }
  const query = new URLSearchParams({ session: payload.session }).toString();
  return requestServe({ method: 'GET', path: `/api/transcript?${query}` }, resolveServeUrl());
});

// The model catalogue bridge (S2): GET /api/models through the main process
// (preload `pipPet.models`). The contract's 502 catalogue failure body rides
// back to the renderer intact.
ipcMain.handle('pet:models', () =>
  requestServe({ method: 'GET', path: '/api/models' }, resolveServeUrl()),
);

// The session list bridge (wave 6, S2/S3): GET /api/sessions through the
// main process (preload `pipPet.sessions`), so the additive typed `steps` and
// `provider` fields reach the pet's step ledger and presence snapshot.
ipcMain.handle('pet:sessions', () =>
  requestServe({ method: 'GET', path: '/api/sessions' }, resolveServeUrl()),
);

// The model selection bridge (S2): POST /api/model through the main process
// (preload `pipPet.selectModel`). An invalid payload is an honest rejection.
ipcMain.handle('pet:model', (event, payload) => {
  if (
    payload === null ||
    typeof payload !== 'object' ||
    typeof payload.model !== 'string' ||
    payload.model.trim().length === 0
  ) {
    return Promise.reject(new Error('pet:model expects {"model": "<id>"}'));
  }
  return requestServe(
    { method: 'POST', path: '/api/model', payload: { model: payload.model } },
    resolveServeUrl(),
  );
});

// Cursor state from the preload: re-enable mouse events only while the
// pointer is over the mascot or its UI; everywhere else the window is
// click-through again.
ipcMain.on('pet:cursor', (event, interactive) => {
  if (!petWindow || typeof interactive !== 'boolean') return;
  petWindow.setIgnoreMouseEvents(!interactive, { forward: true });
});

// Quit control from the pet's lower body (S2): the preload's bridge sends
// pet:quit when the renderer's quit control is pressed; the pet closes
// completely. The global shortcut above remains.
ipcMain.on('pet:quit', () => {
  app.quit();
});

// Zampa eating effect (S2): the renderer steps the pet window's size in
// small visible steps toward the mascot's mouth and restores it afterwards.
// Payloads are validated by the controller (an invalid one is an honest
// rejection, never a mutated window); a second effect while one is active is
// refused; the restore adopts any user move/resize instead of fighting it.
ipcMain.handle('pet:resize', (event, payload) => {
  const result = petResize.handle(payload);
  if (!result.ok) throw new Error(result.error);
  return result.bounds;
});

// Drag-to-move: the preload reports screen-space deltas while the left button
// is held on the mascot; the window follows.
ipcMain.on('pet:drag', (event, message) => {
  if (!petWindow || message === null || typeof message !== 'object') return;
  if (message.type === 'start') {
    const bounds = petWindow.getBounds();
    dragState = {
      screenX: Number(message.x),
      screenY: Number(message.y),
      winX: bounds.x,
      winY: bounds.y,
    };
  } else if (message.type === 'move' && dragState !== null) {
    petWindow.setPosition(
      Math.round(dragState.winX + (Number(message.x) - dragState.screenX)),
      Math.round(dragState.winY + (Number(message.y) - dragState.screenY)),
    );
  } else if (message.type === 'end') {
    dragState = null;
  }
});

app.whenReady().then(() => {
  globalShortcut.register(QUIT_ACCELERATOR, () => {
    app.quit();
  });
  createPetWindow();

  app.on('activate', () => {
    // macOS: re-create the pet when the dock icon is clicked and none exists.
    if (BrowserWindow.getAllWindows().length === 0) createPetWindow();
  });
});

// The pet is a single-window app: closing the window quits.
app.on('window-all-closed', () => {
  app.quit();
});

app.on('will-quit', () => {
  globalShortcut.unregisterAll();
});