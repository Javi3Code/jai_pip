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
 */
const { app, BrowserWindow, globalShortcut, ipcMain, screen } = require('electron');
const path = require('node:path');
const { pathToFileURL } = require('node:url');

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

/** @type {BrowserWindow | null} */
let petWindow = null;
/** Drag-to-move state: screen-space anchor + window position at press. */
let dragState = null;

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