/** Local Electron integration probe. Build first. No assistant, network or microphone. */
const assert = require('node:assert/strict');
const path = require('node:path');
const fs = require('node:fs');
const os = require('node:os');
const { app, BrowserWindow, ipcMain, session } = require('electron');

const profile = fs.mkdtempSync(path.join(os.tmpdir(), 'pip-presence-'));
app.setPath('userData', profile);
app.on('quit', () => fs.rmSync(profile, { recursive: true, force: true }));
const output = process.env.PIP_PROBE_DIR;
const cursor = [];
ipcMain.on('pet:cursor', (_, active) => cursor.push(active));
// Quit-bridge recorder: in check() mode the probe owns the process, so a
// pet:quit send is recorded instead of quitting. The shell probe (real
// main.cjs) pins the real handler: pet:quit → app.quit().
const quits = [];
ipcMain.on('pet:quit', () => quits.push(true));

/** Bounding box of the opaque (alpha > 240) pixels of a captured bitmap. */
function opaqueBox(bmp) {
  let left = Number.MAX_SAFE_INTEGER, right = -1, top = Number.MAX_SAFE_INTEGER, bottom = -1;
  for (let i = 3; i < bmp.length; i += 4) {
    if (bmp[i] > 240) {
      const p = (i - 3) / 4;
      const x = p % 520;
      const y = Math.floor(p / 520);
      if (x < left) left = x;
      if (x > right) right = x;
      if (y < top) top = y;
      if (y > bottom) bottom = y;
    }
  }
  return { left, right, top, bottom, w: right - left + 1, h: bottom - top + 1 };
}

async function check(mode) {
  cursor.length = 0;
  const win = new BrowserWindow({
    width: 520, height: 480, transparent: true, backgroundColor: '#00000000',
    frame: false, hasShadow: false, show: false,
    webPreferences: { preload: path.join(__dirname, 'preload.cjs'), contextIsolation: true,
      backgroundThrottling: false, offscreen: true },
  });
  const wc = win.webContents;
  wc.on('preload-error', (_, _path, error) => console.error('preload:', error.message));
  const evaluate = (code) => wc.executeJavaScript(code);
  const frames = (n) => evaluate(`new Promise(done => {
    let left = ${n}; function next(){ if (--left <= 0) done(true); else requestAnimationFrame(next) }
    requestAnimationFrame(next)
  })`);
  async function capture(label) {
    const image = await wc.capturePage();
    assert(!image.isEmpty(), 'empty Electron capture');
    if (output) fs.writeFileSync(path.join(output, `${mode}-${label}.png`), image.toPNG());
    return image.toBitmap();
  }
  try {
    await win.loadFile(path.join(__dirname, '../dist/index.html'), {
      query: { 'pip-controls': mode, 'pip-reduced-motion': '0' },
    });
    await frames(10);
    const state = await evaluate(`({pet:document.documentElement.hasAttribute('data-desktop-pet'),
      canvas:!!document.querySelector('.stage canvas'), background:getComputedStyle(document.body).backgroundColor})`);
    console.log(mode, state);
    assert(state.canvas, 'production file URL did not mount the mascot canvas');
    assert(state.pet, 'missing desktop mode marker');
    assert.equal(state.background, 'rgba(0, 0, 0, 0)');
    await frames(12);
    const rest = await capture('rest');
    const pixels = rest.length / 4;
    const restBox = opaqueBox(rest);
    console.log({ mode, restBox });
    // S2: the quit control renders on the ball's lower body, between the
    // legs — visible WITHOUT hover (the rest state hides the rack; the quit
    // button must not hide), with an accessible name and keyboard reach.
    const quitCtl = await evaluate(`(() => {
      const b = document.querySelector('.pet-quit');
      if (!b) return null;
      const s = getComputedStyle(b);
      const r = b.getBoundingClientRect();
      return {
        visible: s.visibility === 'visible' && s.display !== 'none' && Number(s.opacity) > 0.9,
        label: b.getAttribute('aria-label') || '',
        cx: (r.left + r.right) / 2,
        cy: (r.top + r.bottom) / 2,
      };
    })()`);
    assert(quitCtl, 'the pet quit control is missing');
    assert(quitCtl.visible, 'the quit control is not visible at rest (no hover)');
    assert(quitCtl.label.length > 0, 'the quit control has no accessible name');
    // Centred on the ball (the window centre is the camera's view centre,
    // where the ball's axis and the feet midpoint project) and on the lower
    // body: inside the rendered form box, below its vertical centre.
    assert(Math.abs(quitCtl.cx - 260) <= 4, 'the quit control is not centred between the legs');
    assert(quitCtl.cy > (restBox.top + restBox.bottom) / 2 && quitCtl.cy < restBox.bottom,
      'the quit control is not on the lower body of the form');
    // Press-to-quit wiring: keyboard Enter and a real mouse press both reach
    // the bridge.
    quits.length = 0;
    await evaluate(`document.querySelector('.pet-quit').focus()`);
    assert(await evaluate(`document.activeElement === document.querySelector('.pet-quit')`),
      'the quit control is not keyboard reachable');
    for (const type of ['keyDown', 'char', 'keyUp']) wc.sendInputEvent({ type, keyCode: 'Enter' });
    await frames(4);
    assert(quits.length >= 1, 'Enter on the quit control did not reach the quit bridge');
    quits.length = 0;
    for (const type of ['mouseDown', 'mouseUp']) {
      wc.sendInputEvent({ type, x: Math.round(quitCtl.cx), y: Math.round(quitCtl.cy), button: 'left', clickCount: 1 });
    }
    await frames(4);
    assert(quits.length >= 1, 'a mouse press on the quit control did not reach the quit bridge');
    // S1: the desktop pet renders the form at half its browser on-screen
    // size. Baseline (full-size, before the pet gate): opaque form box
    // 321x309 px in this 520x480 window. The pet box must measure half of
    // it — the ratio pins the halving in real pixels, with margin for the
    // breath phase and antialiasing.
    const BASE_W = 321, BASE_H = 309;
    assert(restBox.w >= BASE_W * 0.42 && restBox.w <= BASE_W * 0.58,
      `pet form width ${restBox.w} px is not ~half of the ${BASE_W} px baseline`);
    assert(restBox.h >= BASE_H * 0.42 && restBox.h <= BASE_H * 0.58,
      `pet form height ${restBox.h} px is not ~half of the ${BASE_H} px baseline`);
    let clear = 0, solid = 0;
    for (let i = 3; i < rest.length; i += 4) {
      if (rest[i] === 0) clear++;
      if (rest[i] > 240) solid++;
    }
    console.log({ pixels, clear, solid });
    const scale = Math.sqrt(pixels / (520 * 480));
    // S1 geometry: at the halved solve the dark visor centre sits between
    // the eyes ((240,225)/(280,225)) and above the cyan rim (~249): pixel
    // (260, 240) reads the dark faceplate — opaque, and nowhere near the
    // white body.
    const visorDark = (Math.floor(240 * scale) * 520 * scale + Math.floor(260 * scale)) * 4;
    assert(Math.max(...rest.subarray(visorDark, visorDark + 3)) < 100 && rest[visorDark + 3] > 240,
      'the dark visor centre reads dark and opaque at rest');
    assert.equal(await evaluate(`getComputedStyle(document.querySelector('.stt-pill')).visibility`), 'hidden');
    assert(clear > pixels / 2 && solid > pixels * 0.04, 'expected visible pet on transparent desktop');
    assert.equal(rest[3], 0);
    assert.equal(rest.at(-1), 0);
    await frames(22);
    const later = await capture('breath');
    let changed = 0;
    for (let i = 0; i < rest.length; i += 4) {
      if (Math.abs(rest[i] - later[i]) > 12) changed++;
    }
    console.log({ movingPixels: changed });
    assert(changed > 100, 'idle animation is frozen');
    const visible = () => evaluate(`getComputedStyle(document.querySelector('.stt-pill')).visibility === 'visible'`);
    const move = async (x, y) => {
      wc.sendInputEvent({ type: 'mouseMove', x, y });
      await frames(2);
    };
    await move(3, 3);
    await move(92, 110); // empty corner inside the former rectangular hit box
    assert.equal(cursor.at(-1), false, 'empty desktop captured input');
    await move(260, 228); // the visor face at the halved solve (eyes at y 225)
    assert.equal(cursor.at(-1), true, 'visor is not interactive');
    await move(5, 5);
    assert.equal(await visible(), false, 'quick transit revealed tools');
    await move(260, 210);
    await evaluate('new Promise(done => setTimeout(() => done(true), 450))');
    const dwell = await visible();
    assert.equal(dwell, mode === 'hover', 'dwell policy');
    await capture('attention');
    if (dwell) {
      await move(255, 96);
      await move(230, 26);
      await frames(4);
      assert.equal(cursor.at(-1), true, 'cannot cross the transparent gutter to reach controls');
      assert(await visible());
      await move(260, 228);
    }
    for (const type of ['mouseDown', 'mouseUp']) {
      wc.sendInputEvent({ type, x: 260, y: 228, button: 'left', clickCount: 1 });
    }
    await frames(14);
    assert(await evaluate(`!!document.querySelector('.prompt-input')`), 'visor did not open the prompt');
    assert(await visible(), 'tools hidden during prompt');
    const prompt = await capture('prompt');
    // S1 geometry: the visor's bottom cyan rim reads across its straight
    // bottom edge (x 233-287 at the halved solve). Breathing moves the rim
    // vertically: demand an uninterrupted cyan strip across the whole edge,
    // not a single pixel at one phase of the breath.
    let intact = 0;
    for (let y = 242; y < 256; y++) {
      let span = 0;
      for (let x = 236; x <= 284; x++) {
        const offset = (Math.floor(y * scale) * 520 * scale + Math.floor(x * scale)) * 4;
        if (prompt[offset + 1] > 170 && prompt[offset + 2] < 145) span++;
      }
      if (span === 49) intact++;
    }
    assert(intact >= 2, 'the cyan visor rim reads across the lower visor edge');
    const collisions = await evaluate(`(() => {
      const boxes = [...document.querySelectorAll('.pet-rack button,.prompt-panel')].map(e => e.getBoundingClientRect());
      return boxes.filter((a,i) => a.left<0 || a.top<0 || a.right>innerWidth || a.bottom>innerHeight ||
        boxes.slice(i+1).some(b=> a.left<b.right && a.right>b.left && a.top<b.bottom && a.bottom>b.top)).length;
    })()`);
    assert.equal(collisions, 0, 'controls occluded or outside window');
    assert(await evaluate(`Array.from(document.querySelectorAll('.pet-rack > button')).every(b => b.getBoundingClientRect().bottom < 100)`), 'rack covers the headset');
    assert(await evaluate(`document.querySelector('.prompt-panel').getBoundingClientRect().top > 410`), 'empty prompt covers the feet');
    await evaluate(`document.querySelector('.prompt-close').click()`);
    await move(3, 3);
    await evaluate(`document.activeElement.blur(); new Promise(done => setTimeout(() => done(true), 850))`);
    assert.equal(await visible(), false, 'tools did not return to rest');
    await evaluate(`document.querySelector('.visor-control').focus()`);
    for (const type of ['keyDown', 'char', 'keyUp']) wc.sendInputEvent({ type, keyCode: 'Enter' });
    await frames(6);
    assert(await visible());
    assert(await evaluate(`document.activeElement.matches('.prompt-input')`));
    console.log({ mode, dwell, collisions, pressesToTools: dwell ? 0 : 1, promptFocus: true });
    for (const state of ['listening', 'speaking']) {
      await win.loadFile(path.join(__dirname, '../dist/index.html'), { query: {
        'pip-controls': mode, 'pip-state': state, 'pip-reduced-motion': '1' } });
      await frames(25);
      assert(await visible(), 'active controls must not disappear');
      assert.equal(await evaluate(`document.querySelector('.stage').dataset.mascotState`), state);
      await capture(state);
    }
  } finally {
    win.destroy();
  }
}

// There is deliberately no window between variants.
const shellProbe = process.argv.includes('--shell-probe');
const preview = process.argv.includes('--preview') || shellProbe;
if (!preview) app.on('window-all-closed', () => {});
app.whenReady().then(async () => {
  session.defaultSession.webRequest.onBeforeRequest((req, done) => {
    done({ cancel: !/^(file|data|blob):/.test(req.url) });
  });
  session.defaultSession.setPermissionRequestHandler((_wc, _permission, done) => done(false));
  if (preview) {
    delete process.env.VITE_DEV_SERVER_URL;
    if (shellProbe) {
      const limit = setTimeout(() => { console.error('no shell load'); app.exit(1); }, 10000);
      app.once('browser-window-created', (_, win) => {
        win.webContents.once('did-finish-load', async () => {
          try {
            await win.webContents.executeJavaScript(`new Promise(done => {
              let n = 30; function step(){ if (--n <= 0) done(true); else requestAnimationFrame(step) }
              requestAnimationFrame(step);
            })`);
            assert(win.isVisible() && win.isAlwaysOnTop());
            // Focus the overlay before driving it: a focus theft between the
            // moves and the press makes the preload re-enable click-through,
            // which would swallow the synthetic press (pre-existing probe
            // sensitivity in sessions where the window server de-focuses the
            // overlay — not a product behaviour change).
            win.focus();
            assert(await win.webContents.executeJavaScript(`!!document.querySelector('[data-desktop-pet] canvas')`));
            const mode = new URL(win.webContents.getURL()).searchParams.get('pip-controls') || 'hover';
            assert.equal(mode, process.argv.includes('--pip-controls=visor') ? 'visor' : 'hover');
            const image = await win.webContents.capturePage();
            const bitmap = image.toBitmap();
            assert(!image.isEmpty() && bitmap[3] === 0 && bitmap.some((v,i) => i % 4 === 3 && v > 240));
            console.log({ shellBox: opaqueBox(bitmap) });
            if (output) fs.writeFileSync(path.join(output, `shell-${mode}.png`), image.toPNG());
            const wc = win.webContents;
            const move = (x, y) => wc.sendInputEvent({ type: 'mouseMove', x, y });
            move(5, 5);
            move(260, 228);
            const toolsVisible = () => wc.executeJavaScript(`getComputedStyle(document.querySelector('.stt-pill')).visibility === 'visible'`);
            await wc.executeJavaScript('new Promise(done => setTimeout(() => done(true), 450))');
            // A focus theft (blur) during the dwell window makes the preload
            // re-enable click-through and schedule the rack hide — pre-existing
            // probe sensitivity in sessions where the window server de-focuses
            // the overlay. Re-track the visor through the product's own path
            // (bounded) so the asserts below still demand the dwell reveal and
            // an interactive bridge; nothing is relaxed.
            const ensureInteractive = async () => {
              for (let i = 0; i < 4 && cursor.at(-1) !== true; i++) {
                move(260, 228);
                await wc.executeJavaScript('new Promise(done => setTimeout(() => done(true), 250))');
              }
            };
            await ensureInteractive();
            const dwell = await toolsVisible();
            assert.equal(dwell, mode === 'hover');
            assert.equal(cursor.at(-1), true);
            await ensureInteractive();
            for (const type of ['mouseDown', 'mouseUp']) {
              wc.sendInputEvent({ type, x: 260, y: 228, button: 'left', clickCount: 1 });
            }
            await wc.executeJavaScript('new Promise(done => setTimeout(() => done(true), 300))');
            assert(await toolsVisible());
            assert(await wc.executeJavaScript(`!!document.querySelector('.prompt-input')`));
            console.log({ mode, dwell, visor: true, visible: win.isVisible(), alwaysOnTop: win.isAlwaysOnTop(), size: image.getSize() });
            // S2 end to end: the pet's quit control closes the pet completely
            // — the real main.cjs handler turns pet:quit into app.quit().
            assert(await wc.executeJavaScript(`!!document.querySelector('.pet-quit')`),
              'the shell quit control is missing');
            clearTimeout(limit);
            const shellQuit = new Promise((resolve) => app.once('quit', () => resolve(true)));
            await wc.executeJavaScript(`document.querySelector('.pet-quit').click()`);
            const quitGuard = setTimeout(() => { console.error('pet:quit did not quit the app'); app.exit(1); }, 8000);
            await shellQuit;
            clearTimeout(quitGuard);
          } catch (error) { console.error(error); app.exit(1); }
        });
      });
    }
    require('./main.cjs');
    return;
  }
  await check('hover');
  await check('visor');
  // The browser stage (pip serve in a plain browser) gains no quit control:
  // a window without the pet preload carries no data-desktop-pet marker and
  // must render no quit button (S2).
  {
    const win = new BrowserWindow({
      width: 520, height: 480, backgroundColor: '#0a0f1a',
      frame: false, hasShadow: false, show: false,
      webPreferences: { contextIsolation: true, backgroundThrottling: false, offscreen: true },
    });
    const wc = win.webContents;
    try {
      await win.loadFile(path.join(__dirname, '../dist/index.html'), { query: { 'pip-reduced-motion': '0' } });
      await wc.executeJavaScript(`new Promise(done => {
        let left = 10; function next(){ if (--left <= 0) done(true); else requestAnimationFrame(next) }
        requestAnimationFrame(next)
      })`);
      const state = await wc.executeJavaScript(`({
        pet: document.documentElement.hasAttribute('data-desktop-pet'),
        quit: !!document.querySelector('.pet-quit'),
        canvas: !!document.querySelector('.stage canvas'),
      })`);
      console.log({ browser: state });
      assert(state.canvas, 'the browser stage did not mount the mascot');
      assert.equal(state.pet, false, 'the browser stage must not carry the pet marker');
      assert.equal(state.quit, false, 'the browser stage gains no quit control');
    } finally {
      win.destroy();
    }
  }
  app.quit();
}).catch((error) => { console.error(error); process.exitCode = 1; app.exit(1); });
