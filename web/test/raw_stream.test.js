import assert from 'node:assert/strict';
import { mock, test } from 'node:test';
import { createRenderer, h } from 'vue';

import { useRawStream } from '../src/composables/useRawStream.js';

// Enough of a page to mount a component that draws nothing.
const node = () => ({});
const { createApp } = createRenderer({
  createElement: node, createText: node, createComment: node, insert() {}, remove() {},
  setText() {}, setElementText() {}, patchProp() {}, parentNode: () => null, nextSibling: () => null,
});

const sockets = [];
class Socket {
  constructor(url) {
    this.url = String(url);
    this.closed = false;
    sockets.push(this);
  }

  close() { this.closed = true; }

  send(batch) { this.onmessage({ data: JSON.stringify(batch) }); }
}

const listeners = {};
let session = 200;
globalThis.WebSocket = Socket;
globalThis.window = { location: { href: 'https://example.test/app/' } };
globalThis.document = {
  hidden: false,
  addEventListener: (name, fn) => { listeners[name] = fn; },
  removeEventListener: (name) => { delete listeners[name]; },
};
globalThis.fetch = async () => ({ status: session, ok: session === 200 });

const settle = async () => { for (let i = 0; i < 5; i += 1) await null; };
const message = (n) => ({ n, t: 1000 + n, kind: 'position' });
const batch = (...numbers) => ({
  state: 'ok', per_second: 2, counts: { position: numbers.length }, dropped: 0, messages: numbers.map(message),
});

test('the stream reconnects, follows the page and ends with the session', async () => {
  mock.timers.enable({ apis: ['setTimeout', 'Date'] });
  let stream;
  let signedOut = 0;
  const app = createApp({
    setup() {
      stream = useRawStream(() => { signedOut += 1; });
      return () => h('p');
    },
  });
  app.mount({});
  assert.equal(sockets.length, 1);
  assert.equal(sockets[0].url, 'wss://example.test/app/ws/raw');
  sockets[0].send(batch(1, 2));
  assert.equal(stream.status.value.state, 'ok');

  // A brief drop shows nothing: one new socket after the wait, and nothing listed twice.
  sockets[0].onclose();
  assert.equal(stream.status.value.state, 'ok');
  assert.equal(stream.status.value.perSecond, 2);
  mock.timers.tick(1000);
  await settle();
  assert.equal(sockets.length, 2);
  sockets[1].send(batch(1, 2, 3));
  assert.deepEqual(stream.buffer.value.messages.map((m) => m.n), [3, 2, 1]);
  assert.deepEqual(stream.status.value.counts, { position: 3 });

  // Silence for 15 s counts as a drop.
  mock.timers.tick(15000);
  assert.ok(sockets[1].closed);
  // The connection had not stayed up, so the wait has doubled.
  mock.timers.tick(1999);
  await settle();
  assert.equal(sockets.length, 2);
  mock.timers.tick(1);
  await settle();
  assert.equal(sockets.length, 3);

  // A loss that lasts is shown.
  mock.timers.tick(1000);
  assert.equal(stream.status.value.state, 'connecting');
  assert.equal(stream.status.value.perSecond, undefined);
  assert.deepEqual(stream.status.value.counts, { position: 3 });

  // Hidden: closed and no retry. Visible: open again.
  document.hidden = true;
  listeners.visibilitychange();
  assert.ok(sockets[2].closed);
  mock.timers.tick(120000);
  await settle();
  assert.equal(sockets.length, 3);
  document.hidden = false;
  listeners.visibilitychange();
  assert.equal(sockets.length, 4);

  // The session ended: sign out, and do not try again.
  session = 401;
  sockets[3].onclose();
  mock.timers.tick(1000);
  await settle();
  assert.equal(signedOut, 1);
  mock.timers.tick(120000);
  await settle();
  assert.equal(sockets.length, 4);

  app.unmount();
  assert.equal(listeners.visibilitychange, undefined);
  mock.timers.reset();
});

test('a full server is named, and the skipped note goes away', async () => {
  mock.timers.enable({ apis: ['setTimeout', 'Date'] });
  session = 200;
  globalThis.fetch = async (url) => (url === 'ws/raw'
    ? { status: 503, ok: false, json: async () => ({ error: 'too many watchers' }) }
    : { status: 200, ok: true });
  sockets.length = 0;
  let stream;
  const app = createApp({
    setup() {
      stream = useRawStream(() => {});
      return () => h('p');
    },
  });
  app.mount({});

  // Refused twice: the screen asks why.
  sockets[0].onclose();
  mock.timers.tick(1000);
  await settle();
  sockets[1].onclose();
  await settle();
  assert.equal(stream.status.value.full, true);
  mock.timers.tick(2000);
  await settle();
  sockets[2].send({ ...batch(1), dropped: 7 });
  assert.equal(stream.status.value.full, false);
  assert.equal(stream.status.value.dropped, 7);

  // Quiet batches follow; the note ends after 10 s.
  for (let n = 0; n < 3; n += 1) {
    mock.timers.tick(5000);
    sockets[2].send(batch());
  }
  assert.equal(stream.status.value.dropped, 0);

  app.unmount();
  mock.timers.reset();
});
