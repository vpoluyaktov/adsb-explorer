// Takes the README pictures: the built app with invented traffic around San Francisco.
//
//   npm run build
//   node --experimental-websocket tools/screenshots.mjs [name ...]
//
// Needs google-chrome. The street map is loaded from OpenStreetMap, only for the views shown.
// For the radar, AIRSPACE names a saved answer of GET /api/airspace from an instance that has
// run -fetch-maps with the demo location; without it the radar has no map.
import { spawn } from 'node:child_process';
import { mkdir, readFile, writeFile } from 'node:fs/promises';
import http from 'node:http';
import { tmpdir } from 'node:os';
import path from 'node:path';
import * as demo from './demo-traffic.mjs';

const root = path.resolve(import.meta.dirname, '..');
const out = path.resolve(root, '../docs/images');
const PORT = 8765;
const DEBUG_PORT = 9333;
const MAX_BYTES = 300 * 1024;
const sleep = (ms) => new Promise((done) => setTimeout(done, ms));

const PHONE = { width: 393, height: 852, deviceScaleFactor: 3, mobile: true };
const DESKTOP = { width: 1440, height: 900, deviceScaleFactor: 2, mobile: false };

const view3d = (more) => JSON.stringify({
  lat: 37.71, lon: -122.3, zoom: 10, pitch: 60, bearing: 0, shift: 0, ...more,
});
const view2d = (zoom, lat = 37.71, lon = -122.3) => JSON.stringify({ lat, lon, zoom });
const radar = { mode: 'radar', 'view.radar': JSON.stringify({ e: 1, n: -4, range: 25 }) };
// Heights drawn twice as large, so that the curtains leave the map readable.
const in3d = {
  mode: '3d', curtain: 'all', online: 'on', exaggeration: '2',
};

const click = (selector) => `document.querySelector('${selector}').click()`;
const flightsTab = `[...document.querySelectorAll('button')].find((b) => b.textContent.trim() === 'Flights').click()`;
const select = click(`[data-hex="${demo.SELECTED}"]`);
// The selected aircraft's speed report, which the demo decodes field by field.
const speedOnly = click('.raw-kinds .k-velocity');
const openRaw = click('.raw-row.mine');
// Phones have no list on Raw, so the message is found by its sender.
const openRawOfSelected = `new Promise((done, fail) => {
  const end = Date.now() + 20000;
  const timer = setInterval(() => {
    const row = [...document.querySelectorAll('.raw-row')]
      .find((r) => r.textContent.replace(/\\s/g, '').toLowerCase().includes('${demo.SELECTED}'));
    if (row) row.click();
    if (!row && Date.now() < end) return;
    clearInterval(timer);
    if (row) done(); else fail(new Error('no message of the sample flight'));
  }, 100);
})`;

// Starts a replay of the last hour. It plays on while the picture waits, so trails build up.
const replay = [click('.pill-button'), click('.replay-chooser [type=submit]')];
// The sample flight if it is flying at that moment of the replay, else the first listed.
const selectReplayed = `(document.querySelector('[data-hex="${demo.SELECTED}"]') ?? document.querySelector('[data-hex]')).click()`;

const SCENES = {
  'phone-3d': [PHONE, { ...in3d, 'view.3d': view3d({ zoom: 9.7, lat: 37.69 }) }],
  'phone-2d': [PHONE, { mode: '2d', online: 'on', 'view.2d': view2d(10) }],
  'phone-radar': [PHONE, radar],
  'phone-details': [PHONE, { mode: '2d', online: 'on', 'view.2d': view2d(10.6, 37.47, -122.25) }, [select]],
  'phone-settings': [PHONE, { ...in3d, 'view.3d': view3d({ zoom: 9.7 }) }, [click('.settings-button')]],
  'phone-history': [PHONE, { mode: '2d' }, [click('button.count'), flightsTab, click('.flight-card')]],
  'phone-3d-dark': [PHONE, { ...in3d, 'view.3d': view3d({ zoom: 9.7, lat: 37.69 }) }, [], 'dark'],
  'desktop-3d': [DESKTOP, { ...in3d, 'view.3d': view3d({ zoom: 10.4, bearing: -20 }) }, [select]],
  'desktop-2d': [DESKTOP, { mode: '2d', online: 'on', 'view.2d': view2d(10.4) }, [select]],
  'desktop-radar': [DESKTOP, radar],
  'desktop-raw': [DESKTOP, { mode: 'raw' }, [select, speedOnly, openRaw]],
  'phone-raw': [PHONE, { mode: 'raw' }, [speedOnly, openRawOfSelected]],
  'phone-replay': [PHONE, { ...in3d, 'view.3d': view3d({ zoom: 9.7, lat: 37.69 }) }, replay],
  'desktop-replay': [DESKTOP, { mode: '2d', 'view.2d': view2d(10.4) }, [...replay, selectReplayed]],
};

// The server of the built app, with invented answers. It has the real one's security policy.
const CSP = "default-src 'self'; img-src 'self' data: blob: https://tile.openstreetmap.org; connect-src 'self' https://tile.openstreetmap.org";
const TYPES = {
  '.html': 'text/html', '.js': 'text/javascript', '.mjs': 'text/javascript', '.css': 'text/css',
  '.svg': 'image/svg+xml', '.png': 'image/png', '.webmanifest': 'application/manifest+json',
};

async function serve() {
  const airspace = process.env.AIRSPACE
    ? JSON.parse(await readFile(process.env.AIRSPACE, 'utf8')) : { available: false };
  const server = http.createServer(async (request, response) => {
    const { pathname, searchParams } = new URL(request.url, 'http://localhost');
    const reply = (status, type, body) => {
      response.writeHead(status, { 'Content-Type': type, 'Content-Security-Policy': CSP });
      response.end(body);
    };
    if (pathname.startsWith('/api/')) {
      const body = pathname === '/api/airspace' ? airspace : demo.answer(pathname, searchParams);
      reply(body ? 200 : 404, 'application/json', JSON.stringify(body ?? { error: 'not found' }));
      return;
    }
    try {
      const file = path.join(root, 'dist', pathname === '/' ? 'index.html' : path.normalize(pathname));
      reply(200, TYPES[path.extname(file)] || 'application/octet-stream', await readFile(file));
    } catch {
      reply(404, 'text/plain', 'not found');
    }
  });
  await new Promise((done) => server.listen(PORT, '127.0.0.1', done));
  return server;
}

// One headless Chrome, driven over its debugging protocol.
async function browser() {
  // One profile, reused, so that repeated runs do not fill the disk.
  const profile = path.join(tmpdir(), 'adsb-screenshots-chrome');
  const chrome = spawn('google-chrome', ['--headless=new', '--no-first-run', '--disable-component-update',
    '--enable-unsafe-swiftshader', `--user-data-dir=${profile}`, `--remote-debugging-port=${DEBUG_PORT}`,
    'about:blank'], { stdio: 'ignore' });
  let page;
  for (let i = 0; i < 100 && !page; i += 1) {
    await sleep(200);
    page = await fetch(`http://127.0.0.1:${DEBUG_PORT}/json`).then((r) => r.json())
      .then((list) => list.find((target) => target.type === 'page'), () => undefined);
  }
  const socket = new WebSocket(page.webSocketDebuggerUrl);
  await new Promise((done) => socket.addEventListener('open', done));
  const pending = new Map();
  let id = 0;
  socket.addEventListener('message', ({ data }) => {
    const message = JSON.parse(data);
    if (message.method === 'Runtime.exceptionThrown') {
      console.error(message.params.exceptionDetails.exception?.description);
    }
    pending.get(message.id)?.(message);
  });
  const send = (method, params = {}) => new Promise((done, fail) => {
    id += 1;
    pending.set(id, ({ result, error }) => (error ? fail(new Error(error.message)) : done(result)));
    socket.send(JSON.stringify({ id, method, params }));
  });
  const run = async (expression) => {
    const { result, exceptionDetails } = await send('Runtime.evaluate', {
      expression, awaitPromise: true, returnByValue: true,
    });
    if (exceptionDetails) throw new Error(`${expression}: ${exceptionDetails.exception?.description}`);
    return result.value;
  };
  const close = async () => {
    await send('Browser.close');
    chrome.unref();
  };
  return { send, run, close };
}

// Drops the colour profile Chrome adds, so that the file holds the picture alone.
function withoutProfile(webp) {
  const chunks = [];
  for (let at = 12; at < webp.length;) {
    const size = 8 + webp.readUInt32LE(at + 4);
    const chunk = webp.subarray(at, at + size + (size % 2));
    const type = chunk.toString('latin1', 0, 4);
    if (type === 'VP8X') chunk[8] &= ~0x20;
    if (type !== 'ICCP') chunks.push(chunk);
    at += chunk.length;
  }
  const body = Buffer.concat([Buffer.from('WEBP'), ...chunks]);
  const head = Buffer.from('RIFF____');
  head.writeUInt32LE(body.length, 4);
  return Buffer.concat([head, body]);
}

// Runs in the page: scales the picture down, puts phones in a plain frame, and encodes it
// as WebP, without metadata, small enough.
async function finish(png, phone, maxBytes) {
  const image = new Image();
  image.src = `data:image/png;base64,${png}`;
  await image.decode();
  const width = phone ? 640 : 1920;
  const height = Math.round((image.height * width) / image.width);
  const edge = phone ? 14 : 0;
  const canvas = document.createElement('canvas');
  canvas.width = width + 2 * edge;
  canvas.height = height + 2 * edge;
  const context = canvas.getContext('2d');
  const rounded = (x, y, w, h, r) => {
    context.beginPath();
    context.roundRect(x, y, w, h, r);
  };
  if (phone) {
    rounded(0, 0, canvas.width, canvas.height, 74);
    context.fillStyle = '#2b2b31';
    context.fill();
    rounded(1, 1, canvas.width - 2, canvas.height - 2, 73);
    context.strokeStyle = '#8b8b94';
    context.lineWidth = 2;
    context.stroke();
    context.save();
    rounded(edge, edge, width, height, 60);
    context.clip();
  }
  context.imageSmoothingQuality = 'high';
  context.drawImage(image, edge, edge, width, height);
  for (let quality = 0.86; ; quality -= 0.06) {
    const data = canvas.toDataURL('image/webp', quality).split(',')[1];
    if ((data.length * 3) / 4 <= maxBytes || quality < 0.4) return data;
  }
}

await mkdir(out, { recursive: true });
const server = await serve();
const { send, run, close } = await browser();
try {
  await send('Runtime.enable');
  await send('Page.enable');
  const names = process.argv.slice(2);
  for (const name of names.length ? names : Object.keys(SCENES)) {
    const [device, prefs, actions = [], scheme = 'light'] = SCENES[name];
    await send('Emulation.setDeviceMetricsOverride', device);
    await send('Emulation.setTouchEmulationEnabled', { enabled: device.mobile });
    await send('Emulation.setEmulatedMedia', {
      media: 'screen',
      features: [{ name: 'prefers-color-scheme', value: scheme },
        { name: 'pointer', value: device.mobile ? 'coarse' : 'fine' }],
    });
    const { identifier } = await send('Page.addScriptToEvaluateOnNewDocument', {
      source: demo.pageScript(prefs),
    });
    await send('Page.navigate', { url: `http://127.0.0.1:${PORT}/` });
    await sleep(5000);
    for (const action of actions) {
      await run(action);
      await sleep(2500);
    }
    // For the map tiles.
    await sleep(7000);
    const { data } = await send('Page.captureScreenshot');
    await send('Page.removeScriptToEvaluateOnNewDocument', { identifier });
    await send('Emulation.setDeviceMetricsOverride', DESKTOP);
    await send('Page.navigate', { url: 'about:blank' });
    await sleep(300);
    const webp = await run(`(${finish})(${JSON.stringify(data)}, ${device.mobile}, ${MAX_BYTES})`);
    const file = path.join(out, `${name}.webp`);
    await writeFile(file, withoutProfile(Buffer.from(webp, 'base64')));
    console.log(name, `${Math.round((webp.length * 3) / 4 / 1024)} KB`);
  }
} finally {
  await close();
  server.close();
}
