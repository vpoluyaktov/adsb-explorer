import { onBeforeUnmount, onMounted, shallowRef } from 'vue';
import { fetchMe } from '../api.js';
import { addMessages, emptyBuffer, hold } from '../raw/buffer.js';

const MAX_RETRY_MS = 30000;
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
  let retryMs = 1000;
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
    update({
      state: 'connecting', perSecond: undefined, dropped: 0,
    });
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
    }, retryMs);
    retryMs = Math.min(retryMs * 2, MAX_RETRY_MS);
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
      retryMs = 1000;
      const batch = JSON.parse(event.data);
      failures = 0;
      if (batch.dropped) droppedAt = Date.now();
      const recent = Date.now() - droppedAt < DROP_NOTE_MS;
      update({
        state: batch.state,
        error: batch.error || '',
        perSecond: batch.per_second,
        counts: batch.counts || {},
        dropped: recent ? status.value.dropped + (batch.dropped || 0) : 0,
        full: false,
        rates: [...status.value.rates, batch.per_second || 0].slice(-RATE_SAMPLES),
      });
      buffer.value = addMessages(buffer.value, batch.messages || []);
    };
    socket.onclose = lost;
    watchStale();
  }

  function visibility() {
    if (document.hidden) close();
    else {
      retryMs = 1000;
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
  });

  const setHeld = (held) => { buffer.value = hold(buffer.value, held); };

  return { buffer, status, setHeld };
}
