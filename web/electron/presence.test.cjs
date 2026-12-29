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
    let clear = 0, solid = 0;
    for (let i = 3; i < rest.length; i += 4) {
      if (rest[i] === 0) clear++;
      if (rest[i] > 240) solid++;
    }
    console.log({ pixels, clear, solid });
    const scale = Math.sqrt(pixels / (520 * 480));
    const bridge = (Math.floor(210 * scale) * 520 * scale + Math.floor(260 * scale)) * 4;
    assert(Math.max(...rest.subarray(bridge, bridge + 3)) < 100 && rest[bridge + 3] > 240,
      'body breaks through the dark centre of the visor');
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
    await move(260, 210);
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
      await move(260, 210);
    }
    for (const type of ['mouseDown', 'mouseUp']) {
      wc.sendInputEvent({ type, x: 260, y: 210, button: 'left', clickCount: 1 });
    }
    await frames(14);
    assert(await evaluate(`!!document.querySelector('.prompt-input')`), 'visor did not open the prompt');
    assert(await visible(), 'tools hidden during prompt');
    const prompt = await capture('prompt');
    // Breathing moves the rim vertically. Demand an uninterrupted cyan strip
    // across the entire bridge, not a single pixel at one phase of the breath.
    let intact = 0;
    for (let y = 247; y < 270; y++) {
      let span = 0;
      for (let x = 225; x <= 295; x++) {
        const offset = (Math.floor(y * scale) * 520 * scale + Math.floor(x * scale)) * 4;
        if (prompt[offset + 1] > 170 && prompt[offset + 2] < 145) span++;
      }
      if (span === 71) intact++;
    }
    assert(intact >= 2, 'open mouth covers the visor rim');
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
            assert(await win.webContents.executeJavaScript(`!!document.querySelector('[data-desktop-pet] canvas')`));
            const mode = new URL(win.webContents.getURL()).searchParams.get('pip-controls') || 'hover';
            assert.equal(mode, process.argv.includes('--pip-controls=visor') ? 'visor' : 'hover');
            const image = await win.webContents.capturePage();
            const bitmap = image.toBitmap();
            assert(!image.isEmpty() && bitmap[3] === 0 && bitmap.some((v,i) => i % 4 === 3 && v > 240));
            if (output) fs.writeFileSync(path.join(output, `shell-${mode}.png`), image.toPNG());
            const wc = win.webContents;
            const move = (x, y) => wc.sendInputEvent({ type: 'mouseMove', x, y });
            move(5, 5);
            move(260, 210);
            const toolsVisible = () => wc.executeJavaScript(`getComputedStyle(document.querySelector('.stt-pill')).visibility === 'visible'`);
            await wc.executeJavaScript('new Promise(done => setTimeout(() => done(true), 450))');
            const dwell = await toolsVisible();
            assert.equal(dwell, mode === 'hover');
            assert.equal(cursor.at(-1), true);
            for (const type of ['mouseDown', 'mouseUp']) {
              wc.sendInputEvent({ type, x: 260, y: 210, button: 'left', clickCount: 1 });
            }
            await wc.executeJavaScript('new Promise(done => setTimeout(() => done(true), 300))');
            assert(await toolsVisible());
            assert(await wc.executeJavaScript(`!!document.querySelector('.prompt-input')`));
            console.log({ mode, dwell, visor: true, visible: win.isVisible(), alwaysOnTop: win.isAlwaysOnTop(), size: image.getSize() });
            clearTimeout(limit);
            app.quit();
          } catch (error) { console.error(error); app.exit(1); }
        });
      });
    }
    require('./main.cjs');
    return;
  }
  await check('hover');
  await check('visor');
  app.quit();
}).catch((error) => { console.error(error); process.exitCode = 1; app.exit(1); });
