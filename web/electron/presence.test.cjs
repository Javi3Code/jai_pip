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

// S4 probe handler: check() mode owns the process, so it answers the pet
// prompt bridge itself with a deliberately LONG response — the overlap
// assertion measures the real rects at any response length. The delay keeps
// the submit in flight while the probe presses a gadget, so the honest
// gadget failure lands alongside the long response (the work award that
// would unlock a second skin only applies once the result resolves).
// The shell-probe child runs the real main.cjs handler — never register twice.
if (!process.argv.includes('--shell-probe')) {
  const LONG_RESPONSE = Array.from(
    { length: 40 },
    (_, i) => `response line ${i + 1}: ${'x'.repeat(60)}`,
  ).join('\n');
  ipcMain.handle('pet:prompt', async () => {
    await new Promise((resolve) => setTimeout(resolve, 400));
    return { reached: true, status: 200, body: { ok: true, response: LONG_RESPONSE, exitCode: 0 } };
  });
}

/** The honest skins failure text (S4): kept intact — surfaced at the rack, never softened. */
const S4_FAILURE =
  'skins gadget: no other skins unlocked yet — earn achievements, keep a streak and complete quests to unlock more';

/** Count rects that overlap `panel` (zero-area rects never overlap). */
function overlapCount(rects, panel) {
  return rects.filter(
    (r) =>
      r.width > 0 &&
      r.height > 0 &&
      r.left < panel.right &&
      r.right > panel.left &&
      r.top < panel.bottom &&
      r.bottom > panel.top,
  ).length;
}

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
    const query = { 'pip-controls': mode, 'pip-reduced-motion': '0' };
    await win.loadFile(path.join(__dirname, '../dist/index.html'), { query });
    // S4: every mode starts from a fresh save. A long response records real
    // work, which unlocks the second skin (the 'first-steps' achievement) —
    // and a persisted meta save would turn a later pass's skins press into a
    // successful switch instead of the honest failure the rule pins. Clear
    // and reload so both passes see the fresh save (only the default skin
    // unlocked).
    await evaluate('localStorage.clear()');
    await win.loadFile(path.join(__dirname, '../dist/index.html'), { query });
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
    // S4: the rack never covers the prompt panel — at rest AND at any
    // response length — and a gadget failure surfaces at the gadget
    // surface (the rack status region), never as a line inside the panel.
    // The rects below are the real measured layout, not the CSS. Evidence
    // is captured first (both passes) so one run shows every defect, then
    // asserted with exact messages.
    const rectScript = `(el) => { const r = el.getBoundingClientRect(); return { left: r.left, top: r.top, right: r.right, bottom: r.bottom, width: r.width, height: r.height }; }`;
    const measure = async () => evaluate(`(() => {
      const rect = ${rectScript};
      const panelEl = document.querySelector('.prompt-panel');
      const panel = panelEl ? rect(panelEl) : null;
      const status = document.querySelector('.gadget-status');
      const legacy = document.querySelector('.prompt-gadget-error');
      const rackItems = [...document.querySelectorAll('.pet-rack > *')]
        .map(rect)
        .filter((r) => r.width > 0 && r.height > 0);
      const overlaps = (r) => panel !== null &&
        r.left < panel.right && r.right > panel.left && r.top < panel.bottom && r.bottom > panel.top;
      return {
        panel,
        rackOverlapsPanel: rackItems.filter(overlaps).length,
        statusOverlapsPanel: status ? overlaps(rect(status)) : null,
        statusText: status ? status.textContent : null,
        statusInPanel: status ? status.closest('.prompt-panel') !== null : null,
        statusInRack: status ? status.closest('.pet-rack') !== null : null,
        statusAnnounced: status
          ? status.getAttribute('role') === 'status' || status.getAttribute('aria-live') === 'polite'
          : null,
        legacyInPanel: legacy ? legacy.closest('.prompt-panel') !== null : false,
        legacyText: legacy ? legacy.textContent : null,
        mascot: document.querySelector('.stage').dataset.mascotState,
        responseLength: document.querySelector('.chat-row-assistant')?.textContent.length ?? 0,
        responseContained: (() => {
          const el = document.querySelector('.chat-log');
          return el ? el.scrollHeight > el.clientHeight : null;
        })(),
      };
    })()`);
    // Pass 1 — a fresh save holds only the default skin, so the skins press
    // is an honest failure: it must surface at the rack, announced, never
    // inside the prompt panel, and never invent a face (S3/S4).
    await evaluate(`document.querySelector('.skins-gadget').click()`);
    await frames(3);
    const s4 = await measure();
    console.log({ s4 });
    // Pass 2 — any response length: a long answer (the probe's own delayed
    // 'pet:prompt' handler) must never let the panel grow into the rack.
    // The skins press lands while the submit is in flight, so the honest
    // failure (still one unlocked skin) coexists with the long response.
    await evaluate(`(() => {
      const el = document.querySelector('.prompt-input');
      const set = Object.getOwnPropertyDescriptor(window.HTMLTextAreaElement.prototype, 'value').set;
      set.call(el, 'respuesta muy larga');
      el.dispatchEvent(new Event('input', { bubbles: true }));
    })()`);
    await evaluate(`document.querySelector('.prompt-send').click()`);
    await frames(2);
    await evaluate(`document.querySelector('.skins-gadget').click()`);
    for (let i = 0; i < 100; i++) {
      if (await evaluate(`document.querySelector('.chat-row-assistant')?.textContent.startsWith('response line 1')`)) break;
      await new Promise((resolve) => setTimeout(resolve, 50));
    }
    await frames(3);
    const s4Long = await measure();
    console.log({ s4Long });
    // S4 rule 1: the rack (pills + status row) never covers the panel.
    assert.equal(s4.rackOverlapsPanel, 0, 'the rack covers the prompt panel');
    // S4 rule 2: the gadget failure lives at the gadget surface — the
    // honest text intact, announced, not inside the prompt panel; the
    // .prompt-gadget-error block inside the panel is gone.
    assert.equal(s4.statusText, S4_FAILURE, 'the honest skins failure text must surface intact at the rack');
    assert.equal(s4.statusInPanel, false, 'the gadget failure must not render inside the prompt panel');
    assert.equal(s4.statusInRack, true, 'the gadget failure must surface at the rack');
    assert.equal(s4.statusAnnounced, true, 'the gadget failure must be announced (aria-live or equivalent)');
    assert.equal(s4.legacyInPanel, false, 'the .prompt-gadget-error block inside the prompt panel must be gone');
    // S3/S4: the amber «0 !» visor belongs to the mascot `error` state only
    // — a gadget failure (and an unanswered server) never invents that face.
    assert.equal(s4.mascot, 'prompt-open', 'a gadget failure must not put the pet in the error face');
    // S4 rule 1 at any response length: the long response scrolls inside
    // the capped panel; nothing in the rack band touches it.
    assert(s4Long.responseLength > 1000, `the long response must really render (got ${s4Long.responseLength} chars)`);
    assert.equal(s4Long.rackOverlapsPanel, 0, 'the rack covers the prompt panel with a long response');
    assert(s4Long.panel !== null && s4Long.panel.top >= 150,
      `the long panel must stay clear of the rack band (top ${s4Long.panel?.top})`);
    assert.equal(s4Long.responseContained, true, 'the long response must scroll inside its box, never grow the panel');
    assert.equal(s4Long.statusText, S4_FAILURE, 'the honest gadget failure survives the submit alongside the long response');
    assert.equal(s4Long.statusOverlapsPanel, false, 'the gadget status covers the prompt panel');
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
            // S3 end to end (offline, loopback only): the pet's prompt reaches
            // pip serve through the real main.cjs bridge — preload's
            // window.pipPet.prompt → the 'pet:prompt' handler → Node's
            // http/https. A loopback stub answers POST /api/prompt with the
            // frozen success envelope; then, with nothing listening at the
            // configured URL, the prompt states it honestly (naming the URL
            // and that `pip serve` is not running), the draft survives for
            // the retry, nothing hangs in the busy state, and the mascot
            // keeps its rest face — the error face belongs to a failure the
            // server really answered with, never to an absent server.
            {
              const http = require('node:http');
              let stubBody = null;
              const stub = http.createServer((req, res) => {
                let data = '';
                req.on('data', (chunk) => { data += chunk; });
                req.on('end', () => {
                  if (req.method === 'POST' && req.url === '/api/prompt') {
                    stubBody = JSON.parse(data);
                    res.writeHead(200, { 'Content-Type': 'application/json' });
                    res.end(JSON.stringify({ ok: true, response: 'stub-ok', session: 'stub-session', exitCode: 0 }));
                    return;
                  }
                  res.writeHead(404, { 'Content-Type': 'application/json' });
                  res.end(JSON.stringify({ ok: false, error: 'unexpected route', exitCode: 1 }));
                });
              });
              await new Promise((resolve) => stub.listen(0, '127.0.0.1', resolve));
              const stubUrl = `http://127.0.0.1:${stub.address().port}`;
              // A port that was listening a moment ago and is dead now: the
              // honest offline state must name it, not hang on it.
              const dead = http.createServer();
              await new Promise((resolve) => dead.listen(0, '127.0.0.1', resolve));
              const deadUrl = `http://127.0.0.1:${dead.address().port}`;
              dead.close();
              const type = (text) => wc.executeJavaScript(`(() => {
                const el = document.querySelector('.prompt-input');
                const set = Object.getOwnPropertyDescriptor(window.HTMLTextAreaElement.prototype, 'value').set;
                set.call(el, ${JSON.stringify(text)});
                el.dispatchEvent(new Event('input', { bubbles: true }));
              })()`);
              const send = () => wc.executeJavaScript(`document.querySelector('.prompt-send').click()`);
              const mascot = () => wc.executeJavaScript(`document.querySelector('.stage').dataset.mascotState`);
              const until = async (code, label) => {
                for (let i = 0; i < 80; i++) {
                  if (await wc.executeJavaScript(`(() => { ${code} })()`)) return;
                  await new Promise((resolve) => setTimeout(resolve, 50));
                }
                assert.fail(`timed out waiting for ${label}`);
              };
              try {
                // 1. The stub server answers: the response renders, and the
                // stub received the exact frozen body {"prompt": "..."} — no
                // session is held at the first send, so no session key.
                process.env.PIP_SERVE_URL = stubUrl;
                await type('hola');
                await send();
                await until(`return document.querySelector('.chat-row-assistant')?.textContent === 'stub-ok'`, 'the stub response');
                assert(stubBody !== null && stubBody.prompt === 'hola' && stubBody.session === undefined,
                  `the bridge did not forward {"prompt":"hola"} (got ${JSON.stringify(stubBody)})`);
                assert.notEqual(await mascot(), 'error', 'a server-answered success must not show the error face');
                // 2. Nothing listens at the configured URL: the prompt states
                // it honestly, the draft survives, nothing hangs, and the
                // pet keeps its rest face (S3).
                process.env.PIP_SERVE_URL = deadUrl;
                await type('otra vez');
                await send();
                await until(`return !!document.querySelector('.prompt-error')`, 'the honest offline message');
                const error = await wc.executeJavaScript(`document.querySelector('.prompt-error').textContent`);
                assert(error.includes(deadUrl) && error.includes('pip serve') && error.includes('not running'),
                  `the offline message must name the URL and pip serve, got: ${error}`);
                assert.equal(await mascot(), 'prompt-open', 'an absent server must not put the pet in the error face');
                assert.equal(await wc.executeJavaScript(`document.querySelector('.prompt-input').value`), 'otra vez',
                  'the draft must survive so the user can retry');
                assert(!(await wc.executeJavaScript(`!!document.querySelector('.prompt-busy')`)),
                  'the offline submit must not hang in the busy state');
                console.log({ s3: { stub: 'stub-ok', offlineError: error, mascot: await mascot() } });
              } finally {
                delete process.env.PIP_SERVE_URL;
                stub.close();
              }
            }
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
      // S4: the browser stage shares the rack/panel CSS with the pet and
      // keeps the same honesty — no gadget-failure surface paints at rest
      // (no gadget failure has been reported there), and the in-panel
      // .prompt-gadget-error block is gone there too.
      assert.equal(await wc.executeJavaScript(`document.querySelectorAll('.gadget-status, .prompt-gadget-error').length`), 0,
        'the browser stage renders no gadget-failure surface at rest');
    } finally {
      win.destroy();
    }
  }
  // S3 end to end: the shell probe — the real main.cjs prompt bridge, the
  // real preload, the real pet window — runs as a child process (offline:
  // loopback stub and a dead port only). A non-zero exit fails this run.
  {
    const { spawn } = require('node:child_process');
    await new Promise((resolve, reject) => {
      const child = spawn(process.execPath, [path.join(__dirname, 'presence.test.cjs'), '--shell-probe'], { stdio: 'inherit' });
      const guard = setTimeout(() => { child.kill('SIGKILL'); }, 120000);
      child.on('error', (err) => { clearTimeout(guard); reject(err); });
      child.on('exit', (code, signal) => {
        clearTimeout(guard);
        if (code === 0) resolve();
        else reject(new Error(`shell probe child exited (${code ?? signal})`));
      });
    });
  }
  app.quit();
}).catch((error) => { console.error(error); process.exitCode = 1; app.exit(1); });
