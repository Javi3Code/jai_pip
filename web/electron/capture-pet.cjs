/**
 * Headless visual-proof capture + geometric invariant probe for the wave-2
 * surface (T2, odd/tasks/pip-visual-fusion.md, and the parent visual review
 * follow-up: the mascot must read as a clean, fully visible focal point).
 *
 * 1. The pet window: the real built pet page (`web/dist`, built with
 *    `--base=./` by `npm run build:pet`) in an offscreen, frameless,
 *    transparent 520×480 Electron window — the exact geometry of
 *    web/electron/main.cjs (PET_WIDTH / PET_HEIGHT) with the real preload
 *    bridge (`preload.cjs`). The pet bridge handlers are stubbed locally (no
 *    network, no pip serve). Output:
 *    design/pip-chat-surface/.screenshots/wave2-pet.png
 * 2. The browser stage: the same page served over loopback (http://127.0.0.1)
 *    to an offscreen 1280×800 window without the pet preload, with the API
 *    stubbed by the same local server. Output:
 *    design/pip-chat-surface/.screenshots/wave2-browser.png
 *
 * Explicit geometric invariant asserted on the real rendered DOM rects:
 * the orb's clear box (`--pip-orb-*` on the stage: the framing envelope plus
 * its clear margin) NEVER intersects the instrument band rect, the ledger
 * rect or the model panel rect — at rest and with the model panel open, in
 * the 520×480 pet window and in the 1280×800 browser viewport. In the pet
 * window the rendered opaque mascot pixels are additionally proven to sit
 * inside that clear box. Band, ledger and model panel carry no outer
 * glow/shadow (inset-only or none), so no halo can bleed over the sphere.
 *
 * Offline only: every non file/data/blob request is cancelled, and the
 * browser-stage server binds 127.0.0.1 only.
 */
const fs = require('node:fs');
const http = require('node:http');
const os = require('node:os');
const path = require('node:path');
const { app, BrowserWindow, ipcMain, session } = require('electron');
// The real zampa resize controller (the same one electron/main.cjs wires to
// the live pet window): the capture proves the stepped shrink/restore on the
// real window bounds, never a fake.
const { createResizeController } = require('./petResize.cjs');

// Loopback-only capture: bypass any environment proxy so 127.0.0.1 is direct.
app.commandLine.appendSwitch('no-proxy-server');

const profile = fs.mkdtempSync(path.join(os.tmpdir(), 'pip-capture-'));
app.setPath('userData', profile);
app.on('quit', () => fs.rmSync(profile, { recursive: true, force: true }));

const DIST = path.join(__dirname, '..', 'dist');
const OUT_DIR = path.join(__dirname, '..', '..', 'design', 'pip-chat-surface', '.screenshots');
const PET_OUT = path.join(OUT_DIR, 'wave2-pet.png');
const BROWSER_OUT = path.join(OUT_DIR, 'wave2-browser.png');
const ZAMPA_OUT = (n) => path.join(OUT_DIR, `wave4-zampa-${n}.png`);

const ANSWER = [
  '### Qué puedo hacer',
  '',
  'Chateo con el modelo local en el `sandbox` y nada sale a la red sin el guard.',
  '',
  '```bash',
  'pip serve --model qwen4',
  'curl -s 127.0.0.1:8798/api/models',
  '```',
].join('\n');

const MESSAGES = [
  { role: 'user', text: 'que eres capaz de hacer??' },
  { role: 'assistant', text: ANSWER },
  {
    role: 'observation',
    text: 'command "git push" failed: guard denied: push remoto no permitido',
  },
];

const MODELS = [
  { id: 'qwen4', type: 'vlm' },
  { id: 'neutrino-2', type: 'chat' },
];

// Pet bridge stubs (the real handlers live in main.cjs; here the probe owns
// the process so it answers directly, like presence.test.cjs does).
ipcMain.handle('pet:prompt', () => ({
  reached: true,
  status: 200,
  body: { ok: true, response: ANSWER, messages: MESSAGES, session: 'c-7f2a', exitCode: 0 },
}));
ipcMain.handle('pet:transcript', () => ({
  reached: true,
  status: 200,
  body: { ok: true, session: 'c-7f2a', messages: MESSAGES, exitCode: 0 },
}));
ipcMain.handle('pet:models', () => ({
  reached: true,
  status: 200,
  body: { ok: true, active: 'qwen4', models: MODELS, exitCode: 0 },
}));
ipcMain.handle('pet:model', (_event, payload) => ({
  reached: true,
  status: 200,
  body: { ok: true, active: payload && payload.model ? payload.model : 'qwen4', exitCode: 0 },
}));
ipcMain.on('pet:cursor', () => {});
ipcMain.on('pet:quit', () => {});
ipcMain.on('pet:drag', () => {});
// The zampa resize channel (S2): same validated controller as main.cjs, over
// whichever capture window is active (the pet window during capturePet).
let resizeWindow = null;
let resizeController = null;
const resizeCalls = [];
ipcMain.handle('pet:resize', (event, payload) => {
  if (resizeController === null || resizeWindow === null || resizeWindow.isDestroyed()) {
    throw new Error('no pet window is available for pet:resize');
  }
  const result = resizeController.handle(payload);
  if (!result.ok) throw new Error(result.error);
  resizeCalls.push({ payload, bounds: result.bounds });
  if (process.env.PIP_CAPTURE_DEBUG) console.error('resize', JSON.stringify(payload), JSON.stringify(result.bounds));
  return result.bounds;
});

/** Bounding box of the opaque (alpha > 240) pixels of a 520×480 bitmap. */
function opaqueBox(bmp) {
  let left = Number.MAX_SAFE_INTEGER;
  let right = -1;
  let top = Number.MAX_SAFE_INTEGER;
  let bottom = -1;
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

/** Strict rectangle intersection: touching edges are clear. */
function intersects(a, b) {
  return (
    a.left < b.right &&
    a.right > b.left &&
    a.top < b.bottom &&
    a.bottom > b.top
  );
}

/** True when a computed box-shadow is absent or made only of inset layers. */
function isInsetOnlyShadow(shadow) {
  const value = String(shadow || '').trim();
  if (value === '' || value === 'none') return true;
  return value.split(/,(?![^(]*\))/).every((layer) => /\binset\b/.test(layer));
}

const RECT_SCRIPT = `(target) => {
  const el = typeof target === 'string' ? document.querySelector(target) : target;
  if (!el) return null;
  const b = el.getBoundingClientRect();
  return { left: b.left, top: b.top, right: b.right, bottom: b.bottom, width: b.width, height: b.height };
}`;

const MEASURE_SCRIPT = `(() => {
  const r = ${RECT_SCRIPT};
  const stage = document.querySelector('.stage');
  const v = (name) => parseFloat(stage.style.getPropertyValue(name));
  const band = r('.pet-rack');
  const ledger = r('.prompt-panel');
  const panel = r('.model-panel');
  const promptRow = r('.prompt-row');
  const orbClear = {
    left: v('--pip-orb-left'),
    top: v('--pip-orb-top'),
    right: v('--pip-orb-right'),
    bottom: v('--pip-orb-bottom'),
    width: v('--pip-orb-right') - v('--pip-orb-left'),
    height: v('--pip-orb-bottom') - v('--pip-orb-top'),
  };
  const shadow = (sel) => {
    const el = document.querySelector(sel);
    return el ? getComputedStyle(el).boxShadow : null;
  };
  return {
    mode: stage.dataset.surfaceLayout,
    shift: { x: v('--pip-shift-x'), y: v('--pip-shift-y') },
    orbClear,
    band,
    ledger,
    panel,
    promptRow,
    pet: document.documentElement.hasAttribute('data-desktop-pet'),
    canvas: !!document.querySelector('.stage canvas'),
    bodyBackground: getComputedStyle(document.body).backgroundColor,
    sttVisibility: getComputedStyle(document.querySelector('.stt-pill')).visibility,
    quit: (() => {
      const el = document.querySelector('.pet-quit');
      if (!el) return null;
      const b = el.getBoundingClientRect();
      return {
        cx: (b.left + b.right) / 2,
        cy: (b.top + b.bottom) / 2,
        visible: getComputedStyle(el).visibility === 'visible',
      };
    })(),
    bandShadow: shadow('.pet-rack'),
    ledgerShadow: shadow('.prompt-panel'),
    panelShadow: shadow('.model-panel'),
    bandButtons: [...document.querySelectorAll('.pet-rack > button')].map(r),
    rackButtonCount: document.querySelectorAll('.pet-rack > button').length,
    modelEntries: document.querySelectorAll('.model-entry').length,
    chatRows: document.querySelectorAll('.chat-row').length,
    codeCopy: !!document.querySelector('.md-code-copy'),
    observation: !!document.querySelector('.chat-row-observation'),
    spoke: document.querySelector('.orbit-spoke')?.getAttribute('d') ?? null,
    overflow: (() => {
      const el = document.querySelector('.chat-log');
      return el ? { scrollHeight: el.scrollHeight, clientHeight: el.clientHeight } : null;
    })(),
  };
})()`;

function checkInvariants(label, m, expect) {
  const surfaces = [
    ['band', m.band],
    ['ledger', m.ledger],
    ['model panel', m.panel],
  ].filter(([, rect]) => rect !== null);
  for (const [name, rect] of surfaces) {
    expect(
      !intersects(m.orbClear, rect),
      `${label}: orb clear box intersects the ${name} (orb ${JSON.stringify(m.orbClear)}, ${name} ${JSON.stringify(rect)})`,
    );
  }
  for (let i = 0; i < surfaces.length; i++) {
    for (let j = i + 1; j < surfaces.length; j++) {
      expect(
        !intersects(surfaces[i][1], surfaces[j][1]),
        `${label}: ${surfaces[i][0]} intersects the ${surfaces[j][0]}`,
      );
    }
  }
  expect(isInsetOnlyShadow(m.bandShadow), `${label}: band carries an outer glow/shadow (${m.bandShadow})`);
  expect(isInsetOnlyShadow(m.ledgerShadow), `${label}: ledger carries an outer glow/shadow (${m.ledgerShadow})`);
  expect(isInsetOnlyShadow(m.panelShadow), `${label}: model panel carries an outer glow/shadow (${m.panelShadow})`);
  if (m.ledger && m.promptRow) {
    expect(m.promptRow.top >= m.ledger.top - 1 && m.promptRow.bottom <= m.ledger.bottom + 1,
      `${label}: prompt row is not visible inside the ledger`);
  }
  for (const rect of [m.orbClear, ...surfaces.map(([, r]) => r)]) {
    expect(rect.left >= -1, `${label}: surface leaves the frame on the left`);
    expect(rect.top >= -1, `${label}: surface leaves the frame on the top`);
  }
}

function helpers(wc) {
  const evaluate = (code) => wc.executeJavaScript(code);
  const frames = (n) =>
    evaluate(`new Promise(done => {
      let left = ${n}; function next(){ if (--left <= 0) done(true); else requestAnimationFrame(next) }
      requestAnimationFrame(next)
    })`);
  const until = async (condition, label, interval = 50, tries = 100) => {
    for (let i = 0; i < tries; i++) {
      if (await evaluate(condition)) return;
      await new Promise((resolve) => setTimeout(resolve, interval));
    }
    throw new Error(`timed out waiting for ${label}`);
  };
  // Capturing an offscreen window right after a bounds change can race the
  // compositor (Electron rejects with UnknownVizError while the surface
  // resizes): let a couple of frames present and retry the capture.
  const captureStable = async (wc, label) => {
    let lastError = null;
    for (let i = 0; i < 10; i++) {
      await frames(2);
      try {
        const image = await wc.capturePage();
        if (!image.isEmpty()) return image;
      } catch (err) {
        lastError = err;
      }
      await new Promise((resolve) => setTimeout(resolve, 12));
    }
    throw new Error(`could not capture the ${label} frame${lastError ? `: ${lastError.message}` : ''}`);
  };
  const typeAndSend = async (text) => {
    await evaluate(`(() => {
      const el = document.querySelector('.prompt-input');
      const set = Object.getOwnPropertyDescriptor(window.HTMLTextAreaElement.prototype, 'value').set;
      set.call(el, ${JSON.stringify(text)});
      el.dispatchEvent(new Event('input', { bubbles: true }));
    })()`);
    await frames(2);
    await evaluate(`document.querySelector('.prompt-send').click()`);
  };
  return { evaluate, frames, until, typeAndSend, captureStable };
}

async function capturePet(win) {
  const wc = win.webContents;
  wc.on('preload-error', (_page, _path, error) => console.error('preload:', error.message));
  const { evaluate, frames, until, typeAndSend, captureStable } = helpers(wc);
  // Wire the real resize controller over this capture window (S2 zampa
  // proof: the window really shrinks and is restored).
  resizeWindow = win;
  resizeController = createResizeController({
    getBounds: () => win.getBounds(),
    setBounds: (bounds) => win.setBounds(bounds),
  });
  resizeCalls.length = 0;
  const expect = (ok, message) => {
    if (!ok) throw new Error(`pet regression: ${message}`);
  };
  try {
    await win.loadFile(path.join(DIST, 'index.html'), { query: { 'pip-reduced-motion': '0' } });
    await evaluate('localStorage.clear()');
    await win.loadFile(path.join(DIST, 'index.html'), { query: { 'pip-reduced-motion': '0' } });
    await frames(12);

    // Rest state: the rack hides, the clean pet floats on a transparent
    // desktop, the quit control sits on the ball's lower body.
    const rest = await evaluate(MEASURE_SCRIPT);
    const restBitmap = (await wc.capturePage()).toBitmap();
    const restBox = opaqueBox(restBitmap);
    const visorX = Math.round(260 + rest.shift.x);
    const visorY = Math.round(240 + rest.shift.y);
    const visorIndex = (visorY * 520 + visorX) * 4;
    const visorDark =
      Math.max(restBitmap[visorIndex], restBitmap[visorIndex + 1], restBitmap[visorIndex + 2]) < 100 &&
      restBitmap[visorIndex + 3] > 240;
    console.log(JSON.stringify({ petRest: { ...rest, restBox, visorDark, visorX, visorY } }, null, 2));

    expect(rest.pet === true, 'desktop-pet marker missing');
    expect(rest.mode === 'pet', `expected the pet surface mode (got ${rest.mode})`);
    expect(rest.canvas === true, 'mascot canvas did not mount');
    expect(rest.bodyBackground === 'rgba(0, 0, 0, 0)', 'pet body must stay transparent');
    expect(rest.sttVisibility === 'hidden', 'rack must hide at rest in the pet window');
    expect(rest.quit && rest.quit.visible, 'quit control must be visible at rest');
    expect(Math.abs(rest.quit.cx - (260 + rest.shift.x)) <= 4, 'quit control is not centred on the ball');
    expect(rest.quit.cy > (restBox.top + restBox.bottom) / 2 && rest.quit.cy < restBox.bottom,
      'quit control is not on the lower body');
    expect(restBox.w >= 321 * 0.42 && restBox.w <= 321 * 0.58,
      `pet form width ${restBox.w} px is not ~half the baseline`);
    expect(restBox.h >= 309 * 0.42 && restBox.h <= 309 * 0.58,
      `pet form height ${restBox.h} px is not ~half the baseline`);
    expect(visorDark, 'the dark visor centre must read dark and opaque at rest');
    expect(restBitmap[3] === 0 && restBitmap.at(-1) === 0, 'pet corners must stay transparent');
    // The whole rendered ball sits inside the layout's orb clear box.
    expect(restBox.left >= rest.orbClear.left && restBox.right <= rest.orbClear.right,
      `mascot pixels escape the orb clear box horizontally (ball ${restBox.left}..${restBox.right}, clear ${rest.orbClear.left}..${rest.orbClear.right})`);
    expect(restBox.top >= rest.orbClear.top && restBox.bottom <= rest.orbClear.bottom,
      `mascot pixels escape the orb clear box vertically (ball ${restBox.top}..${restBox.bottom}, clear ${rest.orbClear.top}..${rest.orbClear.bottom})`);
    checkInvariants('pet rest', rest, expect);

    // Open the ledger: rack band visible, empty ledger clear of the feet.
    await evaluate(`document.querySelector('.visor-control').click()`);
    await frames(4);
    const empty = await evaluate(MEASURE_SCRIPT);
    console.log(JSON.stringify({ petEmptyPrompt: empty }, null, 2));
    expect(empty.ledger && empty.ledger.top > 260, 'the ledger must sit below the orb clear box');
    expect(empty.rackButtonCount === 8, 'the instrument band must keep all 8 gadget pills');
    expect(empty.bandButtons.every((b) => b.bottom <= empty.band.bottom + 1), 'band pills escape the band rect');
    expect(empty.bandButtons.every((b) => b.bottom < 100), 'the instrument band must stay in the top 100px');
    expect(empty.bandButtons.every((b, i) => !empty.bandButtons.slice(i + 1).some((o) => intersects(b, o))),
      'rack pills overlap each other');
    checkInvariants('pet empty ledger', empty, expect);

    // Send a prompt: the bridge answers with the markdown turn + guard row.
    await typeAndSend('que eres capaz de hacer??');
    await until(`!!document.querySelector('.chat-row-assistant')`, 'the assistant row');
    await frames(4);
    // Open the model panel (radial spoke) with the stubbed catalogue.
    await evaluate(`document.querySelector('.models-gadget').click()`);
    await until(`document.querySelectorAll('.model-entry').length >= 2`, 'the model catalogue');
    // Let the transient work-completed juice burst settle so the proof shows
    // the clean, settled mascot.
    // The send above also ran the zampa effect (S2): wait for it to finish
    // and the window to restore so the normal-state proof is settled.
    await until(
      `document.querySelector('.stage').dataset.zampaActive !== '1'`,
      'the first zampa restore',
      20,
      400,
    );
    await evaluate('new Promise(done => setTimeout(() => done(true), 1400))');
    await frames(10);
    expect(win.getBounds().width === 520 && win.getBounds().height === 480,
      'the pet window must be restored to 520x480 before the normal-state capture');

    const metrics = await evaluate(MEASURE_SCRIPT);
    console.log(JSON.stringify({ petFinal: { ...metrics, restBox, visorDark } }, null, 2));
    expect(metrics.chatRows === 3, `expected 3 chat rows (got ${metrics.chatRows})`);
    expect(metrics.codeCopy, 'markdown code block copy control missing');
    expect(metrics.observation, 'observation row missing');
    expect(metrics.modelEntries === 2, 'model panel did not render both entries');
    expect(metrics.spoke !== null, 'the radial spoke from the orb is missing');
    expect(metrics.ledger.height >= 180, `pet ledger height ${metrics.ledger.height} px is not readable`);
    expect(metrics.ledger.bottom <= 480 && metrics.promptRow.bottom <= 480, 'prompt row leaves the frame');
    checkInvariants('pet with model panel open', metrics, expect);

    const image = await wc.capturePage();
    if (image.isEmpty()) throw new Error('empty Electron capture');
    const size = image.getSize();
    if (size.width !== 520 || size.height !== 480) {
      throw new Error(`unexpected capture size ${size.width}x${size.height}`);
    }
    fs.mkdirSync(OUT_DIR, { recursive: true });
    fs.writeFileSync(PET_OUT, image.toPNG());
    const bitmap = image.toBitmap();
    let opaque = 0;
    for (let i = 3; i < bitmap.length; i += 4) if (bitmap[i] > 240) opaque++;
    console.log(JSON.stringify({ out: PET_OUT, size, opaquePixels: opaque, bytes: fs.statSync(PET_OUT).size }));

    // ---------------------------------------------------------------
    // Zampa eating effect proof (S2, wave 4): close the model panel, keep
    // the ledger open and send a prompt. The pet window itself shrinks in
    // small visible steps toward the mouth, the mouth opens exaggeratedly
    // wide, the ledger is drawn into the mouth and swallowed, then the
    // window returns to its normal size. Three frames are captured and
    // inspected (start, mid-shrink with mouth wide, swallowed).
    // ---------------------------------------------------------------
    await evaluate(`document.querySelector('.model-panel-close').click()`);
    await frames(4);
    resizeCalls.length = 0;
    const zampaStage = `document.querySelector('.stage').dataset`;
    await typeAndSend('zampa: come el frente');

    // Frame 1 — start: the effect just began (window almost full, mouth
    // opening, ledger still fully visible).
    await until(
      `${zampaStage}.zampaActive === '1' && ${zampaStage}.zampaPhase === 'shrink' && Number(${zampaStage}.zampaStep) >= 1`,
      'the zampa start frame',
      10,
      400,
    );
    const startImage = await captureStable(wc, 'zampa start');
    fs.writeFileSync(ZAMPA_OUT(1), startImage.toPNG());

    // Frame 2 — mid-shrink with the mouth exaggerated wide.
    await until(
      `${zampaStage}.zampaPhase === 'shrink' && Number(${zampaStage}.zampaStep) >= 7`,
      'the zampa mid-shrink frame',
      8,
      400,
    );
    const midImage = await captureStable(wc, 'zampa mid');
    fs.writeFileSync(ZAMPA_OUT(2), midImage.toPNG());
    const midMetrics = await evaluate(`(() => {
      const d = document.querySelector('.stage').dataset;
      return { phase: d.zampaPhase, step: Number(d.zampaStep), swallow: Number(d.zampaSwallow) };
    })()`);

    // Frame 3 — swallowed: the front end (ledger) is drawn into the mouth
    // at the smallest window size.
    await until(
      `${zampaStage}.zampaPhase === 'swallow' && Number(${zampaStage}.zampaSwallow) >= 0.85`,
      'the zampa swallowed frame',
      6,
      400,
    );
    const swallowedImage = await captureStable(wc, 'zampa swallowed');
    fs.writeFileSync(ZAMPA_OUT(3), swallowedImage.toPNG());
    const swallowedMetrics = await evaluate(`(() => {
      const d = document.querySelector('.stage').dataset;
      return { phase: d.zampaPhase, step: Number(d.zampaStep), swallow: Number(d.zampaSwallow) };
    })()`);

    // The effect completes and the window is restored to its normal size.
    await until(`${zampaStage}.zampaActive !== '1'`, 'the zampa restore', 20, 400);
    await frames(8);
    const restored = win.getBounds();
    const restoredStage = await evaluate(`(() => {
      const el = document.querySelector('.stage');
      return { inlineTransform: el.style.transform, inlineWidth: el.style.width, transform: getComputedStyle(el).transform };
    })()`);
    const steps = resizeCalls.filter((c) => c.payload && c.payload.phase === 'step');
    const scales = steps.map((c) => c.payload.scale);
    const sizes = steps.map((c) => `${c.bounds.width}x${c.bounds.height}`);
    const distinctScales = [...new Set(scales)];
    // The steps are the shrink (down to the small final size) followed by
    // the restore (back up to full size): split at the minimum.
    const minScale = Math.min(...scales);
    const minIndex = scales.lastIndexOf(minScale);
    const shrinkScales = scales.slice(0, minIndex + 1);
    const restoreScales = scales.slice(minIndex + 1);
    const decreasing = shrinkScales.every((v, i) => i === 0 || v < shrinkScales[i - 1]);
    const restoring =
      restoreScales.every((v, i) => i === 0 || v > restoreScales[i - 1]) &&
      restoreScales[restoreScales.length - 1] === 1;
    const startSize = startImage.getSize();
    const midSize = midImage.getSize();
    const swallowedSize = swallowedImage.getSize();
    console.log(JSON.stringify({
      zampa: {
        frames: { start: startSize, mid: midSize, swallowed: swallowedSize },
        midMetrics,
        swallowedMetrics,
        resizeCalls: resizeCalls.length,
        steps: steps.length,
        distinctScales: distinctScales.length,
        decreasing,
        restoring,
        shrinkSteps: shrinkScales.length,
        restoreSteps: restoreScales.length,
        sizes,
        restored,
        restoredStage,
        outputs: [ZAMPA_OUT(1), ZAMPA_OUT(2), ZAMPA_OUT(3)],
      },
    }, null, 2));
    expect(shrinkScales.length >= 8, `the zampa must emit >= 8 shrink steps (got ${shrinkScales.length})`);
    expect(new Set(shrinkScales).size >= 8, `expected >= 8 distinct shrink scales (got ${new Set(shrinkScales).size})`);
    expect(decreasing, 'the shrink steps must be strictly decreasing down to the small size');
    expect(restoring, 'the restore steps must be strictly increasing back to full size');
    expect(minScale <= 0.4, `the shrink must reach a small final size (got ${minScale})`);
    expect(startSize.width > midSize.width, 'the window must visibly shrink between start and mid');
    expect(midSize.width > swallowedSize.width || midSize.width === 198, 'the window reaches its small final size');
    expect(swallowedSize.width <= 220 && swallowedSize.height <= 220,
      `the swallowed frame must be at the small final size (got ${swallowedSize.width}x${swallowedSize.height})`);
    expect(restored.width === 520 && restored.height === 480,
      `the pet window must be restored to 520x480 (got ${restored.width}x${restored.height})`);
    expect(restoredStage.inlineTransform === '' && restoredStage.inlineWidth === '',
      'the stage motion must be cleared after the effect');
    // The normal-state proof (wave2-pet.png, captured above with the full
    // surface) stays accurate: the restored window measures 520x480 and the
    // restored capture proves the settled pet is whole again.
    await evaluate(`document.querySelector('.prompt-close').click()`);
    await frames(6);
    const normal = await wc.capturePage();
    if (normal.isEmpty()) throw new Error('empty restored capture');
    const normalSize = normal.getSize();
    expect(normalSize.width === 520 && normalSize.height === 480, 'restored capture must be 520x480');
    console.log(JSON.stringify({ restoredCapture: { size: normalSize } }));

    // ---------------------------------------------------------------
    // Reduced motion (S2): the deterministic `pip-reduced-motion=1`
    // override mirrors the OS preference — NO window resize, no scale
    // motion; a brief honest indicator instead.
    // ---------------------------------------------------------------
    await win.loadFile(path.join(DIST, 'index.html'), { query: { 'pip-reduced-motion': '1' } });
    await evaluate('localStorage.clear()');
    await win.loadFile(path.join(DIST, 'index.html'), { query: { 'pip-reduced-motion': '1' } });
    await frames(10);
    resizeCalls.length = 0;
    const boundsBefore = win.getBounds();
    await evaluate(`document.querySelector('.visor-control').click()`);
    await frames(4);
    await typeAndSend('zampa con movimiento reducido');
    await until(`!!document.querySelector('.zampa-notice')`, 'the reduced-motion zampa indicator', 10, 300);
    await frames(3);
    const noticeText = await evaluate(`document.querySelector('.zampa-notice').textContent`);
    const reducedMid = await evaluate(`(() => {
      const el = document.querySelector('.stage');
      return {
        transform: getComputedStyle(el).transform,
        inlineTransform: el.style.transform,
        active: el.dataset.zampaActive || null,
        phase: el.dataset.zampaPhase || null,
      };
    })()`);
    const boundsMid = win.getBounds();
    await until(`!document.querySelector('.zampa-notice')`, 'the reduced-motion indicator to end', 20, 300);
    const boundsAfter = win.getBounds();
    console.log(JSON.stringify({
      reducedMotion: { noticeText, reducedMid, boundsBefore, boundsMid, boundsAfter, resizeCalls: resizeCalls.length },
    }, null, 2));
    expect(resizeCalls.length === 0, 'reduced motion must not resize the pet window');
    expect(boundsMid.width === 520 && boundsMid.height === 480, 'reduced motion keeps the window size');
    expect(reducedMid.transform === 'none' && reducedMid.inlineTransform === '',
      'reduced motion must not scale the stage');
    expect(reducedMid.phase === 'notice', `the reduced-motion notice phase is expected (got ${reducedMid.phase})`);
    expect(typeof noticeText === 'string' && noticeText.length > 0, 'the indicator states something honest');
    expect(boundsAfter.width === 520 && boundsAfter.height === 480, 'the window stays at its normal size');
  } finally {
    win.destroy();
    resizeWindow = null;
    resizeController = null;
  }
}

/** Loopback-only stub for the browser stage (same API envelopes). */
function startBrowserServer() {
  const server = http.createServer((req, res) => {
    const url = new URL(req.url, 'http://127.0.0.1');
    const json = (body) => {
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify(body));
    };
    if (req.method === 'GET' && url.pathname === '/') {
      res.writeHead(200, { 'Content-Type': 'text/html' });
      res.end(fs.readFileSync(path.join(DIST, 'index.html')));
      return;
    }
    if (req.method === 'GET' && url.pathname.startsWith('/assets/')) {
      const file = path.join(DIST, url.pathname);
      if (!file.startsWith(path.join(DIST, 'assets'))) {
        res.writeHead(403).end();
        return;
      }
      const type = url.pathname.endsWith('.css') ? 'text/css' : 'text/javascript';
      res.writeHead(200, { 'Content-Type': type });
      res.end(fs.readFileSync(file));
      return;
    }
    if (url.pathname === '/api/gadgets') return json({ ok: true, gadgets: [], exitCode: 0 });
    if (url.pathname === '/api/sessions') return json({ ok: true, sessions: [], exitCode: 0 });
    if (url.pathname === '/api/models') {
      return json({ ok: true, active: 'qwen4', models: MODELS, exitCode: 0 });
    }
    if (url.pathname === '/api/transcript') {
      return json({ ok: true, session: 'c-7f2a', messages: MESSAGES, exitCode: 0 });
    }
    if (url.pathname === '/api/prompt' && req.method === 'POST') {
      let data = '';
      req.on('data', (chunk) => { data += chunk; });
      req.on('end', () =>
        json({ ok: true, response: ANSWER, messages: MESSAGES, session: 'c-7f2a', exitCode: 0 }),
      );
      return;
    }
    if (url.pathname === '/api/model' && req.method === 'POST') {
      let data = '';
      req.on('data', (chunk) => { data += chunk; });
      req.on('end', () => {
        let model = 'qwen4';
        try {
          model = JSON.parse(data).model || model;
        } catch {
          // keep the default active id
        }
        json({ ok: true, active: model, exitCode: 0 });
      });
      return;
    }
    res.writeHead(404, { 'Content-Type': 'application/json' });
    res.end(JSON.stringify({ ok: false, error: 'unexpected route', exitCode: 1 }));
  });
  return new Promise((resolve) => server.listen(0, '127.0.0.1', () => resolve(server)));
}

async function captureBrowser(win) {
  const server = await startBrowserServer();
  const base = `http://127.0.0.1:${server.address().port}/`;
  const wc = win.webContents;
  const { evaluate, frames, until, typeAndSend } = helpers(wc);
  const expect = (ok, message) => {
    if (!ok) throw new Error(`browser regression: ${message}`);
  };
  try {
    await win.loadURL(base);
    await evaluate('localStorage.clear()');
    await win.loadURL(base);
    await frames(12);
    await evaluate(`document.querySelector('.visor-control').click()`);
    await frames(4);
    await typeAndSend('que eres capaz de hacer??');
    await until(`!!document.querySelector('.chat-row-assistant')`, 'the assistant row');
    await frames(4);
    await evaluate(`document.querySelector('.models-gadget').click()`);
    await until(`document.querySelectorAll('.model-entry').length >= 2`, 'the model catalogue');
    // Let the transient work-completed juice burst settle so the proof shows
    // the settled mascot (no burst particles crossing the rails).
    await evaluate('new Promise(done => setTimeout(() => done(true), 1400))');
    await frames(10);
    const metrics = await evaluate(MEASURE_SCRIPT);
    console.log(JSON.stringify({ browser: metrics }, null, 2));
    expect(metrics.mode === 'rails', `expected the browser rails layout (got ${metrics.mode})`);
    expect(metrics.pet === false && metrics.quit === null, 'the browser stage must not carry the pet marker/quit');
    expect(metrics.chatRows === 3 && metrics.codeCopy && metrics.observation, 'browser chat rows incomplete');
    expect(metrics.modelEntries === 2, 'browser model panel did not render both entries');
    expect(metrics.ledger.height >= 240, `browser ledger height ${metrics.ledger.height} px is not readable`);
    expect(metrics.ledger.right <= 1280 && metrics.ledger.bottom <= 800, 'browser ledger leaves the frame');
    checkInvariants('browser with model panel open', metrics, expect);
    const image = await wc.capturePage();
    if (image.isEmpty()) throw new Error('empty Electron capture');
    const size = image.getSize();
    fs.mkdirSync(OUT_DIR, { recursive: true });
    fs.writeFileSync(BROWSER_OUT, image.toPNG());
    console.log(JSON.stringify({ out: BROWSER_OUT, size, bytes: fs.statSync(BROWSER_OUT).size }));

    // Browser-stage zampa (S2): no pet window to resize, so the same effect
    // runs as a CSS transform scale on the stage anchored at the mouth.
    const zampaStage = `document.querySelector('.stage').dataset`;
    await typeAndSend('zampa en el navegador');
    await until(
      `${zampaStage}.zampaActive === '1' && ${zampaStage}.zampaPhase === 'shrink' && Number(${zampaStage}.zampaStep) >= 3`,
      'the browser zampa shrink',
      8,
      400,
    );
    const midTransform = await evaluate(`getComputedStyle(document.querySelector('.stage')).transform`);
    const midStage = await evaluate(`(() => {
      const el = document.querySelector('.stage');
      const style = getComputedStyle(el);
      return { transform: style.transform, origin: style.transformOrigin, phase: el.dataset.zampaPhase };
    })()`);
    const scaleOf = (matrix) => {
      const m = /matrix\(([^)]+)\)/.exec(matrix || '');
      if (!m) return null;
      const parts = m[1].split(',').map((v) => Number(v.trim()));
      return Math.hypot(parts[0], parts[1]);
    };
    const browserScale = scaleOf(midTransform);
    await until(`${zampaStage}.zampaActive !== '1'`, 'the browser zampa restore', 20, 400);
    await frames(6);
    const afterStage = await evaluate(`(() => {
      const el = document.querySelector('.stage');
      return { inlineTransform: el.style.transform, transform: getComputedStyle(el).transform };
    })()`);
    console.log(JSON.stringify({ browserZampa: { midStage, browserScale, afterStage } }, null, 2));
    expect(browserScale !== null && browserScale < 1 && browserScale > 0.3,
      `the browser stage must scale down toward the mouth (got ${midTransform})`);
    expect(browserScale < 0.85, `the browser stage must be visibly shrunk mid-effect (got ${browserScale})`);
    expect(afterStage.inlineTransform === '', 'the browser stage scale must be cleared after the effect');
  } finally {
    win.destroy();
    server.close();
  }
}

app.whenReady().then(async () => {
  session.defaultSession.webRequest.onBeforeRequest((req, done) => {
    const local = req.url.startsWith('http://127.0.0.1:') || req.url.startsWith('http://localhost:');
    const offline = !/^(file|data|blob):/.test(req.url) && !local;
    done({ cancel: offline });
  });
  session.defaultSession.setPermissionRequestHandler((_wc, _permission, done) => done(false));
  // Both windows are created up front: on macOS an offscreen window created
  // after another one was destroyed cannot load (ERR_FAILED), so the two
  // captures share the process with both surfaces alive.
  const browserWin = new BrowserWindow({
    width: 1280,
    height: 800,
    frame: false,
    hasShadow: false,
    show: false,
    webPreferences: { contextIsolation: true, backgroundThrottling: false, offscreen: true },
  });
  const petWin = new BrowserWindow({
    width: 520,
    height: 480,
    transparent: true,
    backgroundColor: '#00000000',
    frame: false,
    hasShadow: false,
    show: false,
    webPreferences: {
      preload: path.join(__dirname, 'preload.cjs'),
      contextIsolation: true,
      backgroundThrottling: false,
      offscreen: true,
    },
  });
  try {
    await captureBrowser(browserWin);
    await capturePet(petWin);
    app.quit();
  } catch (error) {
    console.error(error);
    app.exit(1);
  }
});
