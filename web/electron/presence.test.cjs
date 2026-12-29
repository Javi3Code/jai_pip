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
    await win.loadFile(path.join(__dirname, '../dist/index.html'), { query: { 'pip-controls': mode } });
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
  } finally {
    win.destroy();
  }
}

app.whenReady().then(async () => {
  session.defaultSession.webRequest.onBeforeRequest((req, done) => {
    done({ cancel: !/^(file|data|blob):/.test(req.url) });
  });
  session.defaultSession.setPermissionRequestHandler((_wc, _permission, done) => done(false));
  await check('hover');
  app.quit();
}).catch((error) => { console.error(error); process.exitCode = 1; app.exit(1); });
