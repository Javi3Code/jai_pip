/**
 * Local Electron integration probe. Build first. No assistant, network or
 * microphone. Wave-2 composition (odd/tasks/pip-visual-fusion.md, S2/S3): the
 * probe imports the app's own surface layout module (web/src/surface/layout.ts)
 * and asserts the rendered pet window against that solve — the mascot's clear
 * box, the 2×4 instrument band, the right-docked model panel and the
 * full-width ledger — instead of hardcoded wave-1 pixel positions.
 */
const assert = require('node:assert/strict');
const path = require('node:path');
const fs = require('node:fs');
const os = require('node:os');
const { app, BrowserWindow, ipcMain, session } = require('electron');

// Wave-2 surface geometry (odd/tasks/pip-visual-fusion.md, S2/S3): the probe
// imports the real layout module the app renders from, so its expectations
// cannot drift from the composition. The module is plain TypeScript (no DOM,
// no three.js) and Electron's Node strips the types on require.
const surfaceGeometry = require(path.join(__dirname, '../src/surface/layout.ts'));
/** The real pet window geometry (web/electron/main.cjs PET_WIDTH/PET_HEIGHT). */
const PET_VIEWPORT = { width: 520, height: 480 };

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
  ipcMain.handle('pet:models', () => ({
    reached: true, status: 200,
    body: { ok: true, active: 'qwen4', models: [{ id: 'qwen4', type: 'vlm' }, { id: 'neutrino-2', type: 'chat' }], exitCode: 0 },
  }));
  ipcMain.handle('pet:model', (_event, payload) => ({
    reached: true, status: 200,
    body: { ok: true, active: payload && payload.model ? payload.model : 'qwen4', exitCode: 0 },
  }));
  ipcMain.handle('pet:transcript', () => ({
    reached: true, status: 200,
    body: { ok: true, session: 'p-1', messages: [], exitCode: 0 },
  }));
  ipcMain.handle('pet:sessions', () => ({
    reached: true, status: 200,
    body: { ok: true, sessions: [], exitCode: 0 },
  }));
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

/** A layout rect ({left, top, width, height}) as edges. */
function rectOf(rect) {
  return { left: rect.left, top: rect.top, right: rect.left + rect.width, bottom: rect.top + rect.height };
}

/** Strict rectangle intersection: touching edges are clear. */
function intersects(a, b) {
  return a.left < b.right && a.right > b.left && a.top < b.bottom && a.bottom > b.top;
}

/** True when `inner` sits inside `outer` (slack for sub-pixel layout). */
function containedIn(inner, outer, slack = 1) {
  return (
    inner.left >= outer.left - slack &&
    inner.top >= outer.top - slack &&
    inner.right <= outer.right + slack &&
    inner.bottom <= outer.bottom + slack
  );
}

/** True when two edge rects agree on every edge within `tolerance` px. */
function rectNear(a, b, tolerance = 1) {
  if (!a || !b) return false;
  return (
    Math.abs(a.left - b.left) <= tolerance &&
    Math.abs(a.top - b.top) <= tolerance &&
    Math.abs(a.right - b.right) <= tolerance &&
    Math.abs(a.bottom - b.bottom) <= tolerance
  );
}

/** Number of distinct clusters in `values` (a value joins the cluster of the
 * previous one when it is within `gap`). */
function clusterCount(values, gap) {
  const sorted = [...values].sort((a, b) => a - b);
  let count = 0;
  let last = -Infinity;
  for (const value of sorted) {
    if (value - last > gap) {
      count += 1;
      last = value;
    }
  }
  return count;
}

/** One pixel of a 520×480 BGRA capture (Electron's toBitmap channel order). */
function sample(bmp, x, y) {
  const i = (Math.round(y) * 520 + Math.round(x)) * 4;
  return { b: bmp[i], g: bmp[i + 1], r: bmp[i + 2], a: bmp[i + 3] };
}

// The rendered surface measured from the live DOM: the real rects, the
// layout solve published on the stage (App.tsx writes the module's numbers
// as --pip-* custom properties) and the controls.
const MEASURE = `(() => {
  const rect = (sel) => {
    const el = document.querySelector(sel);
    if (!el) return null;
    const b = el.getBoundingClientRect();
    return { left: b.left, top: b.top, right: b.right, bottom: b.bottom, width: b.width, height: b.height };
  };
  const stage = document.querySelector('.stage');
  const v = (name) => parseFloat(stage.style.getPropertyValue(name));
  return {
    surfaceLayout: stage.dataset.surfaceLayout,
    shift: { x: v('--pip-shift-x'), y: v('--pip-shift-y') },
    clear: {
      left: v('--pip-orb-left'), top: v('--pip-orb-top'),
      right: v('--pip-orb-right'), bottom: v('--pip-orb-bottom'),
    },
    band: rect('.pet-rack'),
    pills: [...document.querySelectorAll('.pet-rack > button')].map((el) => {
      const b = el.getBoundingClientRect();
      return { left: b.left, top: b.top, right: b.right, bottom: b.bottom };
    }),
    ledger: rect('.prompt-panel'),
    promptRow: rect('.prompt-row'),
    panel: rect('.model-panel'),
    modelEntries: document.querySelectorAll('.model-entry').length,
    chatRows: document.querySelectorAll('.chat-row').length,
    quit: (() => {
      const el = document.querySelector('.pet-quit');
      if (!el) return null;
      const style = getComputedStyle(el);
      const b = el.getBoundingClientRect();
      return {
        visible: style.visibility === 'visible' && style.display !== 'none' && Number(style.opacity) > 0.9,
        label: el.getAttribute('aria-label') || '',
        left: b.left, top: b.top, right: b.right, bottom: b.bottom,
        cx: (b.left + b.right) / 2,
        cy: (b.top + b.bottom) / 2,
      };
    })(),
  };
})()`;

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
  const visible = () => evaluate(`getComputedStyle(document.querySelector('.stt-pill')).visibility === 'visible'`);
  const move = async (x, y) => {
    wc.sendInputEvent({ type: 'mouseMove', x, y });
    await frames(2);
  };
  const press = async (x, y) => {
    for (const type of ['mouseDown', 'mouseUp']) {
      wc.sendInputEvent({ type, x: Math.round(x), y: Math.round(y), button: 'left', clickCount: 1 });
    }
  };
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
    // The wave-2 composition (odd/tasks/pip-visual-fusion.md, S2): the pet
    // surface is solved by the app's own layout module
    // (web/src/surface/layout.ts) — the mascot docked top-left below the
    // instrument band, the radial model panel docked right, the ledger below
    // the ball's clear box. The probe compares the rendered surface against
    // that module's solve, so the layout and the window cannot drift apart.
    const layout = surfaceGeometry.surfaceLayout({
      viewport: PET_VIEWPORT,
      desktopPet: true,
      // The panel size is only consulted when the model panel opens; the
      // rest-state solve (shift, ball box, band, ledger top) never reads it.
      panel: { width: 0, height: 0 },
    });
    const restDom = await evaluate(MEASURE);
    console.log({ mode, restBox, restDom, layout });
    // S2: the pet surface runs the layout module's pet solve: the published
    // canvas shift and ball clear box are the module's numbers.
    assert.equal(restDom.surfaceLayout, 'pet', `the pet window must run the pet surface layout (got ${restDom.surfaceLayout})`);
    assert(Math.abs(restDom.shift.x - layout.shift.x) <= 0.2 && Math.abs(restDom.shift.y - layout.shift.y) <= 0.2,
      `the stage shift (${restDom.shift.x}, ${restDom.shift.y}) is not the layout solve (${layout.shift.x}, ${layout.shift.y})`);
    assert(rectNear(restDom.clear, rectOf(layout.formClearBox), 0.2),
      `the published clear box ${JSON.stringify(restDom.clear)} is not the layout clear box ${JSON.stringify(rectOf(layout.formClearBox))}`);
    // S2: the ball's clear box sits inside the frame and never touches the
    // instrument band (the ledger and model panel are proven disjoint when
    // they open below).
    assert(containedIn(restDom.clear, { left: 0, top: 0, right: PET_VIEWPORT.width, bottom: PET_VIEWPORT.height }, 1),
      `the ball clear box ${JSON.stringify(restDom.clear)} leaves the pet window`);
    assert(restDom.band, 'the instrument band did not render');
    assert(rectNear(restDom.band, rectOf(layout.band), 1.5),
      `the rendered instrument band ${JSON.stringify(restDom.band)} is not the layout band ${JSON.stringify(rectOf(layout.band))}`);
    assert(!intersects(restDom.clear, restDom.band), 'the ball clear box intersects the instrument band');
    const orb = layout.orb.center;
    assert(containedIn({ left: orb.x, top: orb.y, right: orb.x, bottom: orb.y }, restDom.clear, 0),
      `the orb centre (${orb.x}, ${orb.y}) is outside the ball clear box`);
    // The whole rendered ball sits inside that clear box.
    assert(restBox.left >= restDom.clear.left && restBox.right <= restDom.clear.right &&
      restBox.top >= restDom.clear.top && restBox.bottom <= restDom.clear.bottom,
      `mascot pixels escape the ball clear box (ball ${restBox.left}..${restBox.right} x ${restBox.top}..${restBox.bottom}, clear ${JSON.stringify(restDom.clear)})`);
    // S2: the quit control renders on the docked ball's lower body — visible
    // WITHOUT hover (the rest state hides the rack; the quit button must not
    // hide), with an accessible name and keyboard reach.
    const quitCtl = restDom.quit;
    assert(quitCtl, 'the pet quit control is missing');
    assert(quitCtl.visible, 'the quit control is not visible at rest (no hover)');
    assert(quitCtl.label.length > 0, 'the quit control has no accessible name');
    // It rides the canvas shift: centred on the orb's axis and sitting on the
    // ball's lower body, inside the rendered pixels and the clear box.
    assert(Math.abs(quitCtl.cx - orb.x) <= 4,
      `the quit control (cx ${quitCtl.cx}) is not centred on the ball (cx ${orb.x})`);
    assert(quitCtl.cy > (restBox.top + restBox.bottom) / 2 && quitCtl.cy < restBox.bottom,
      'the quit control is not on the lower body of the form');
    assert(containedIn(quitCtl, restBox, 1.5),
      `the quit control ${JSON.stringify(quitCtl)} does not sit on the ball's rendered pixels`);
    assert(containedIn(quitCtl, restDom.clear, 1.5), 'the quit control leaves the ball clear box');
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
    let clearPixels = 0, solid = 0;
    for (let i = 3; i < rest.length; i += 4) {
      if (rest[i] === 0) clearPixels++;
      if (rest[i] > 240) solid++;
    }
    console.log({ pixels, clearPixels, solid });
    const scale = Math.sqrt(pixels / (PET_VIEWPORT.width * PET_VIEWPORT.height));
    const stride = Math.round(PET_VIEWPORT.width * scale);
    const sampler = (bmp) => (x, y) => {
      const i = (Math.floor(y * scale) * stride + Math.floor(x * scale)) * 4;
      return { b: bmp[i], g: bmp[i + 1], r: bmp[i + 2], a: bmp[i + 3] };
    };
    const at = sampler(rest);
    // S1/S2: the dark visor faceplate is the focal point of the docked orb:
    // the orb centre the layout solve docks (canvas centre + shift) reads
    // dark and opaque at rest, nowhere near the white body.
    const visor = at(orb.x, orb.y);
    assert(Math.max(visor.r, visor.g, visor.b) < 100 && visor.a > 240,
      `the dark visor centre reads dark and opaque at rest (got ${JSON.stringify(visor)})`);
    // S2: the two cyan eye pills flank the faceplate (±20, -15 around the orb
    // centre — the mascot's own eye geometry). Breathing sways them a few
    // pixels, so scan a window inside the ball clear box for bright cyan.
    const cyanIn = (cx, cy) => {
      let count = 0;
      for (let y = Math.round(cy) - 8; y <= Math.round(cy) + 8; y++) {
        for (let x = Math.round(cx) - 8; x <= Math.round(cx) + 8; x++) {
          const p = at(x, y);
          if (p.a > 200 && p.g > 190 && p.b > 190 && p.r < 180) count++;
        }
      }
      return count;
    };
    for (const [name, eye] of [['left', { x: orb.x - 20, y: orb.y - 15 }], ['right', { x: orb.x + 20, y: orb.y - 15 }]]) {
      assert(containedIn(
        { left: eye.x - 8, top: eye.y - 8, right: eye.x + 8, bottom: eye.y + 8 }, restDom.clear, 0),
        `the ${name} eye window leaves the ball clear box`);
      const cyan = cyanIn(eye.x, eye.y);
      assert(cyan >= 20, `the ${name} cyan eye does not read inside the clear box (got ${cyan} cyan px)`);
    }
    assert.equal(await evaluate(`getComputedStyle(document.querySelector('.stt-pill')).visibility`), 'hidden');
    assert(clearPixels > pixels / 2 && solid > pixels * 0.04, 'expected visible pet on transparent desktop');
    // The desktop shows through all four corners of the frameless window.
    for (const [cx, cy] of [[0, 0], [519, 0], [0, 479], [519, 479]]) {
      assert.equal(sample(rest, cx, cy).a, 0, `the ${cx},${cy} corner must stay transparent`);
    }
    await frames(22);
    const later = await capture('breath');
    let changed = 0;
    for (let i = 0; i < rest.length; i += 4) {
      if (Math.abs(rest[i] - later[i]) > 12) changed++;
    }
    console.log({ movingPixels: changed });
    assert(changed > 100, 'idle animation is frozen');
    // S2: a press on the visible visor face opens the prompt shell. The
    // press point is read off the rendered faceplate (the cyan rim row at
    // the orb's centre column, less the plate's half height) so breathing
    // never moves it out of the plate.
    let rimRow = null;
    for (let y = Math.ceil(orb.y); y <= Math.floor(restDom.clear.bottom); y++) {
      const p = at(orb.x, y);
      if (p.g > 170 && p.r < 145) { rimRow = y; break; }
    }
    assert(rimRow !== null, 'the cyan visor rim does not read below the dark faceplate');
    const visorPress = { x: Math.round(orb.x), y: Math.round(rimRow - 18) };
    assert(containedIn({ left: visorPress.x, top: visorPress.y, right: visorPress.x, bottom: visorPress.y },
      restDom.clear, 0), 'the visor press point leaves the ball clear box');
    await move(visorPress.x, visorPress.y);
    await press(visorPress.x, visorPress.y);
    await frames(14);
    assert(await evaluate(`!!document.querySelector('.prompt-input')`), 'visor did not open the prompt');
    assert(await visible(), 'tools hidden during prompt');
    const prompt = await capture('prompt');
    // S1/S2: the visor's bottom cyan rim reads across its straight bottom
    // edge (the wave-1 span, shifted with the docked canvas). Breathing moves
    // the rim vertically: demand an uninterrupted cyan strip across the
    // whole edge, not a single pixel at one phase of the breath.
    const promptAt = sampler(prompt);
    let intact = 0;
    for (let y = Math.round(orb.y + 2); y <= Math.round(orb.y + 16); y++) {
      let span = 0;
      for (let x = Math.round(orb.x - 24); x <= Math.round(orb.x + 24); x++) {
        const p = promptAt(x, y);
        if (p.g > 170 && p.r < 145) span++;
      }
      if (span === 49) intact++;
    }
    assert(intact >= 2, 'the cyan visor rim reads across the lower visor edge');
    const promptDom = await evaluate(MEASURE);
    console.log({ mode, promptDom });
    const collisions = await evaluate(`(() => {
      const boxes = [...document.querySelectorAll('.pet-rack button,.prompt-panel')].map(e => e.getBoundingClientRect());
      return boxes.filter((a,i) => a.left<0 || a.top<0 || a.right>innerWidth || a.bottom>innerHeight ||
        boxes.slice(i+1).some(b=> a.left<b.right && a.right>b.left && a.top<b.bottom && a.bottom>b.top)).length;
    })()`);
    assert.equal(collisions, 0, 'controls occluded or outside window');
    // S2: the instrument band holds the whole gadget rack as a 2×4 grid in
    // the pet window — every pill inside the band, none overlapping.
    assert.equal(promptDom.pills.length, 8, 'the instrument band must keep all 8 gadget pills');
    for (const pill of promptDom.pills) {
      assert(containedIn(pill, promptDom.band, 1.5),
        `a band pill ${JSON.stringify(pill)} escapes the instrument band`);
    }
    assert.equal(clusterCount(promptDom.pills.map((p) => p.top), 10), 2,
      'the pet instrument band must lay its gadget pills out in 2 rows');
    assert.equal(clusterCount(promptDom.pills.map((p) => p.left), 10), 4,
      'the pet instrument band must lay its gadget pills out in 4 columns');
    for (let i = 0; i < promptDom.pills.length; i++) {
      for (let j = i + 1; j < promptDom.pills.length; j++) {
        assert(!intersects(promptDom.pills[i], promptDom.pills[j]), 'band pills overlap each other');
      }
    }
    // S2: the ledger docks at the layout module's ledger slot, full width
    // below the ball's clear box, never covering the ball's rendered pixels.
    assert(promptDom.ledger, 'the ledger did not render');
    assert(Math.abs(promptDom.ledger.top - layout.ledger.top) <= 1,
      `the ledger top ${promptDom.ledger.top} is not the layout ledger top ${layout.ledger.top}`);
    assert(Math.abs(promptDom.ledger.left - layout.ledger.left) <= 1 &&
      Math.abs(promptDom.ledger.right - (layout.ledger.left + layout.ledger.width)) <= 1,
      `the ledger ${JSON.stringify(promptDom.ledger)} does not span the layout ledger slot`);
    assert(promptDom.ledger.bottom <= PET_VIEWPORT.height + 1, 'the ledger leaves the frame');
    assert(!intersects(restDom.clear, promptDom.ledger), 'the ball clear box intersects the ledger');
    assert(!intersects(restBox, promptDom.ledger), 'the ledger covers the rendered ball');
    // The prompt row stays inside the ledger and inside the frame.
    assert(promptDom.promptRow, 'the prompt row did not render');
    assert(containedIn(promptDom.promptRow, { left: 0, top: 0, right: PET_VIEWPORT.width, bottom: PET_VIEWPORT.height }, 1),
      'the prompt row leaves the frame');
    assert(containedIn(promptDom.promptRow, promptDom.ledger, 2), 'the prompt row leaves the ledger');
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
    assert(s4Long.panel !== null && s4Long.panel.top >= layout.ledger.top - 1,
      `the long ledger must stay clear of the instrument band (top ${s4Long.panel?.top})`);
    assert.equal(s4Long.responseContained, true, 'the long response must scroll inside its box, never grow the panel');
    assert.equal(s4Long.statusText, S4_FAILURE, 'the honest gadget failure survives the submit alongside the long response');
    assert.equal(s4Long.statusOverlapsPanel, false, 'the gadget status covers the prompt panel');
    // S2/S3: the transcript/chat renders the turn in the ledger.
    const chat = await evaluate(`({
      user: !!document.querySelector('.chat-log .chat-row-user'),
      assistant: !!document.querySelector('.chat-log .chat-row-assistant'),
      observation: !!document.querySelector('.chat-log'),
    })`);
    console.log({ mode, chat });
    assert(chat.user && chat.assistant, 'the transcript/chat rows did not render in the ledger');
    // S2: the model panel docks as a radial spoke right of the docked ball —
    // inside the frame, clear of the ball's clear box and never overlapping
    // the ledger, with the catalogue really rendered inside it.
    await evaluate(`document.querySelector('.models-gadget').click()`);
    for (let i = 0; i < 60; i++) {
      if (await evaluate(`document.querySelectorAll('.model-entry').length >= 2`)) break;
      await new Promise((resolve) => setTimeout(resolve, 50));
    }
    await frames(4);
    const panelDom = await evaluate(MEASURE);
    console.log({ mode, panelDom });
    assert(panelDom.panel, 'the model panel did not render');
    assert.equal(panelDom.modelEntries, 2, 'the model panel did not render both catalogue entries');
    assert(containedIn(panelDom.panel, { left: 0, top: 0, right: PET_VIEWPORT.width, bottom: PET_VIEWPORT.height }, 1),
      `the model panel ${JSON.stringify(panelDom.panel)} leaves the frame`);
    // Solved with the real measured panel size: the docked rect must be the
    // layout module's panel slot (right-docked at the frame margin, below the
    // band) — the probe hardcodes no panel size of its own.
    const panelSolve = surfaceGeometry.surfaceLayout({
      viewport: PET_VIEWPORT,
      desktopPet: true,
      panel: { width: panelDom.panel.width, height: panelDom.panel.height },
    });
    assert(rectNear(panelDom.panel, rectOf(panelSolve.panel), 1.5),
      `the model panel ${JSON.stringify(panelDom.panel)} is not the layout panel ${JSON.stringify(rectOf(panelSolve.panel))}`);
    assert(panelDom.panel.left >= panelDom.clear.right, 'the model panel is not docked right of the ball');
    assert(!intersects(panelDom.clear, panelDom.panel), 'the ball clear box intersects the model panel');
    assert(!intersects(panelDom.panel, promptDom.ledger), 'the model panel overlaps the ledger');
    assert(!intersects(panelDom.panel, panelDom.band), 'the model panel overlaps the instrument band');
    await evaluate(`document.querySelector('.model-panel-close').click()`);
    await frames(4);
    await evaluate(`document.querySelector('.prompt-close').click()`);
    await move(3, 3);
    await evaluate(`document.activeElement.blur(); new Promise(done => setTimeout(() => done(true), 850))`);
    assert.equal(await visible(), false, 'tools did not return to rest');
    // S2: the preload's click-through bridge follows the rendered ball. Empty
    // desktop (including an empty corner of the ball's own bounding box)
    // stays click-through; the docked ball itself is interactive.
    await move(3, 3);
    await move(restBox.left + 3, restBox.top + 3);
    assert.equal(cursor.at(-1), false, 'empty desktop captured input');
    const ballPoint = { x: Math.round(orb.x), y: Math.round(orb.y - 14) };
    await move(ballPoint.x, ballPoint.y);
    assert.equal(cursor.at(-1), true,
      'the rendered ball is not interactive: hovering the docked visor left the pet bridge click-through');
    await move(5, 5);
    assert.equal(await visible(), false, 'quick transit revealed tools');
    await move(Math.round(orb.x), Math.round(orb.y));
    await evaluate('new Promise(done => setTimeout(() => done(true), 450))');
    const dwell = await visible();
    assert.equal(dwell, mode === 'hover', 'dwell policy');
    await capture('attention');
    if (dwell) {
      // Cross the transparent gutter between the ball and the instrument band
      // to reach a rack pill: the gutter reads transparent, the pill is
      // interactive and the revealed rack stays up.
      const pill = promptDom.pills[0];
      const gutterY = Math.round((restDom.clear.top + restBox.top) / 2);
      await move(Math.round(orb.x), gutterY);
      assert.equal(cursor.at(-1), false, 'the transparent gutter captured input');
      await move(Math.round((pill.left + pill.right) / 2), Math.round((pill.top + pill.bottom) / 2));
      await frames(4);
      assert.equal(cursor.at(-1), true, 'cannot cross the transparent gutter to reach controls');
      assert(await visible(), 'the revealed rack hid before the pill was reached');
      await move(ballPoint.x, ballPoint.y);
    }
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
            // Wave-2 composition: the ball is docked top-left by the stage's
            // layout shift, so the hover point and the visor press are read
            // off the rendered surface, never hardcoded window coordinates.
            const petPoint = await wc.executeJavaScript(`(() => {
              const stage = document.querySelector('.stage');
              const x = innerWidth / 2 + parseFloat(stage.style.getPropertyValue('--pip-shift-x'));
              const y = innerHeight / 2 + parseFloat(stage.style.getPropertyValue('--pip-shift-y'));
              return { x: Math.round(x), y: Math.round(y) };
            })()`);
            const size = image.getSize();
            const pixelScale = size.width / 520;
            let rimRow = null;
            for (let y = Math.round(petPoint.y * pixelScale); y < size.height; y++) {
              const i = (y * size.width + Math.round(petPoint.x * pixelScale)) * 4;
              if (bitmap[i + 1] > 170 && bitmap[i + 2] < 145) { rimRow = y / pixelScale; break; }
            }
            assert(rimRow !== null, 'the cyan visor rim does not read in the shell capture');
            const visorPoint = { x: petPoint.x, y: Math.round(rimRow - 18) };
            const move = (x, y) => wc.sendInputEvent({ type: 'mouseMove', x, y });
            move(5, 5);
            move(visorPoint.x, visorPoint.y);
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
                move(visorPoint.x, visorPoint.y);
                await wc.executeJavaScript('new Promise(done => setTimeout(() => done(true), 250))');
              }
            };
            await ensureInteractive();
            const dwell = await toolsVisible();
            assert.equal(dwell, mode === 'hover', 'the docked ball did not reveal the rack on hover after the dwell');
            assert.equal(cursor.at(-1), true, 'the rendered ball is not interactive in the shell window');
            await ensureInteractive();
            for (const type of ['mouseDown', 'mouseUp']) {
              wc.sendInputEvent({ type, x: visorPoint.x, y: visorPoint.y, button: 'left', clickCount: 1 });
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
