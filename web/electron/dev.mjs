/**
 * PIP desktop-pet shell — dev launcher (`npm run electron:dev`).
 *
 * Starts the Vite dev server, waits until it is ready, then starts Electron
 * pointed at it (VITE_DEV_SERVER_URL). Ctrl+C / SIGTERM tears both down.
 * Kept as a tiny script instead of a dependency so the wiring stays minimal.
 */
import { createRequire } from 'node:module';
import { spawn } from 'node:child_process';

const require = createRequire(import.meta.url);
const PORT = 5173;
const DEV_SERVER_URL = `http://localhost:${PORT}/`;

// The electron npm package resolves to the path of the Electron binary.
const electronBinary = require('electron');

const vite = spawn('npm', ['run', 'dev', '--', '--port', String(PORT), '--strictPort'], {
  stdio: ['ignore', 'pipe', 'inherit'],
});

let electron = null;

function shutdown(code) {
  for (const child of [electron, vite]) {
    if (child && child.exitCode === null) child.kill('SIGTERM');
  }
  process.exit(code);
}

vite.stdout.on('data', (chunk) => {
  const text = chunk.toString();
  process.stdout.write(`[vite] ${text}`);
  if (electron !== null || !text.includes(DEV_SERVER_URL)) return;
  electron = spawn(electronBinary, ['.'], {
    stdio: 'inherit',
    env: { ...process.env, VITE_DEV_SERVER_URL: DEV_SERVER_URL },
  });
  electron.on('exit', (code) => shutdown(code ?? 0));
});

vite.on('exit', (code) => shutdown(code ?? 0));
process.on('SIGINT', () => shutdown(0));
process.on('SIGTERM', () => shutdown(0));