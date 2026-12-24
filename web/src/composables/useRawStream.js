import { onBeforeUnmount, onMounted, shallowRef } from 'vue';
import { fetchMe } from '../api.js';
import { addMessages, emptyBuffer, hold } from '../raw/buffer.js';
import {
  backoff, createGrace, createPacer, MIN_RETRY_MS,
} from '../raw/pacing.js';
// A batch arrives at least every 5 s.
const STALE_MS = 15000;
const RATE_SAMPLES = 60;
// How long skipped messages are worth mentioning.
const DROP_NOTE_MS = 10000;

// The stream of messages, open only while the page is visible.
export function useRawStream(onUnauthorized) {
  const buffer = shallowRef(emptyBuffer());
  const status = shallowRef({
    state: 'connecting', perSecond: undefined, counts: {}, dropped: 0, rates: [], error: '',
    // The server has as many watchers as it takes.
    full: false,
  });
  let socket;
  let id = 0;
  let retryMs = MIN_RETRY_MS;
  // When the current connection delivered its first and its latest batch.
  let upSince;
  let upUntil;
  let retryTimer;
  let staleTimer;
  let failures = 0;
  let droppedAt = 0;

  function close() {
    id += 1;
    clearTimeout(staleTimer);
    clearTimeout(retryTimer);
    if (!socket) return;
    socket.onmessage = null;
    socket.onclose = null;
    socket.close();
    socket = undefined;
  }

  const update = (changes) => { status.value = { ...status.value, ...changes }; };

  const pacer = createPacer((batch) => {
    if (batch.dropped) droppedAt = Date.now();
    const recent = Date.now() - droppedAt < DROP_NOTE_MS;
    update({
      dropped: recent ? status.value.dropped + batch.dropped : 0,
      ...(batch.state && {
        state: batch.state,
        error: batch.error || '',
        perSecond: batch.per_second,
        counts: batch.counts || {},
        rates: [...status.value.rates, batch.per_second || 0].slice(-RATE_SAMPLES),
      }),
    });
    buffer.value = addMessages(buffer.value, batch.messages);
  }, () => !buffer.value.messages.length);

  // A short loss goes unnoticed: the screen keeps what it shows.
  const grace = createGrace(() => {
    pacer.flush();
    update({ state: 'connecting', perSecond: undefined, dropped: 0 });
  });

  // A WebSocket does not show why it was refused; a plain request does.
  async function askWhy() {
    const current = id;
    try {
      const response = await fetch('ws/raw');
      const full = response.status === 503 && (await response.json()).error === 'too many watchers';
      if (current === id) update({ full });
    } catch {
      // Unreachable: the screen keeps saying it is connecting.
    }
  }

  function lost() {
    close();
    failures += 1;
    grace.lose();
    const { delay, next } = backoff(retryMs, upSince ? upUntil - upSince : 0);
    retryMs = next;
    upSince = undefined;
    if (failures > 1) askWhy();
    const current = id;
    retryTimer = setTimeout(async () => {
      // A WebSocket does not tell why it failed, so ask about the session.
      try {
        const response = await fetchMe();
        if (current !== id) return;
        if (response.status === 401) {
          onUnauthorized();
          return;
        }
      } catch (err) {
        console.warn('server unavailable:', err);
      }
      if (current === id) connect();
    }, delay);
  }

  function watchStale() {
    clearTimeout(staleTimer);
    staleTimer = setTimeout(lost, STALE_MS);
  }

  function connect() {
    close();
    const url = new URL('ws/raw', window.location.href);
    url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
    socket = new WebSocket(url);
    socket.onmessage = (event) => {
      watchStale();
      upUntil = Date.now();
      upSince ??= upUntil;
      failures = 0;
      const batch = JSON.parse(event.data);
      if (batch.state === 'connecting') {
        // The server waiting for its receiver is a short loss too; keep the last figures.
        grace.lose();
        pacer.add({ messages: batch.messages, dropped: batch.dropped });
      } else {
        grace.recover();
        pacer.add(batch, batch.state !== status.value.state);
      }
      if (status.value.full) update({ full: false });
    };
    socket.onclose = lost;
    watchStale();
  }

  function visibility() {
    if (document.hidden) {
      // No timer stays behind on a hidden page.
      close();
      pacer.flush();
      grace.recover();
    } else {
      retryMs = MIN_RETRY_MS;
      upSince = undefined;
      grace.lose();
      connect();
    }
  }

  onMounted(() => {
    document.addEventListener('visibilitychange', visibility);
    if (!document.hidden) connect();
  });
  onBeforeUnmount(() => {
    document.removeEventListener('visibilitychange', visibility);
    close();
    grace.recover();
    pacer.flush();
  });

  const setHeld = (held) => { buffer.value = hold(buffer.value, held); };

  return { buffer, status, setHeld };
}
