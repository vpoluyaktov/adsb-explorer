import { onBeforeUnmount, onMounted, ref, shallowRef } from 'vue';
import { fetchMe, fetchTrails } from '../api.js';
import { assignColors } from '../colors.js';
import { extendTrails, mergeTrails, pruneTrails } from '../lib.js';

const MAX_RETRY_MS = 30000;
// Snapshots arrive every second; silence this long means a dead connection.
const STALE_MS = 15000;
// Silence this long when the page comes back means the socket did not survive.
const RESUME_STALE_MS = 3000;
const SESSION_TIMEOUT_MS = 10000;

export function useFeed(onUnauthorized) {
  const view = shallowRef({
    aircraft: [], trails: new Map(), receiver: undefined, decoder: undefined, connection: 'connecting',
    colors: new Map(),
  });
  const trailNotice = ref('');

  let trails = new Map();
  let online = [];
  let socket;
  let connectionId = 0;
  let snapshotTime;
  let snapshotReceived;
  let retryMs = 1000;
  let staleTimer;
  let retryTimer;
  // Time of the last message or connection attempt.
  let lastActivity = 0;

  const update = (changes) => { view.value = { ...view.value, ...changes, trails }; };

  // Call whenever the aircraft or the trails have changed.
  const colorsFor = (aircraft) => assignColors(view.value.colors,
    aircraft.map((item) => item.hex), [...trails.keys()], online);

  // The online aircraft get their colors from the same place as the own ones.
  function paintOnline(hexes) {
    online = hexes;
    const colors = colorsFor(view.value.aircraft);
    if (colors !== view.value.colors) update({ colors });
  }

  // Server time in Unix seconds, estimated while the decoder is not reporting it.
  const serverNow = () => snapshotTime + (Date.now() - snapshotReceived) / 1000;

  function applySnapshot(snapshot) {
    const { aircraft, decoder, location: receiver } = snapshot;
    if (decoder.ok) {
      snapshotTime = Date.parse(snapshot.now) / 1000;
      snapshotReceived = Date.now();
      extendTrails(trails, aircraft, snapshotTime);
    } else if (snapshotTime !== undefined) {
      pruneTrails(trails, serverNow());
    }
    update({
      aircraft, decoder, receiver, connection: 'live', colors: colorsFor(aircraft),
    });
  }

  async function loadTrails(id) {
    try {
      const response = await fetchTrails();
      if (id !== connectionId) return;
      if (response.status === 401) {
        onUnauthorized();
        return;
      }
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      const body = await response.json();
      if (id !== connectionId) return;
      const newest = Object.values(body.trails).flatMap((points) => points.slice(-1))
        .reduce((max, point) => Math.max(max, point.t), 0);
      trails = mergeTrails(body.trails, trails, snapshotTime === undefined ? newest : serverNow());
      trailNotice.value = '';
      update({ colors: colorsFor(view.value.aircraft) });
    } catch (err) {
      console.warn('loading trails failed:', err);
      if (id === connectionId) trailNotice.value = `Earlier trails unavailable: ${err.message}`;
    }
  }

  function closeSocket() {
    clearTimeout(staleTimer);
    connectionId += 1;
    if (!socket) return;
    socket.onopen = null;
    socket.onmessage = null;
    socket.onclose = null;
    socket.close();
    socket = undefined;
  }

  function drop() {
    closeSocket();
    clearTimeout(retryTimer);
    trails = new Map();
    snapshotTime = undefined;
    update({ aircraft: [], decoder: undefined, connection: 'lost' });
  }

  function disconnect() {
    drop();
    scheduleReconnect();
  }

  function watchStale() {
    clearTimeout(staleTimer);
    staleTimer = setTimeout(disconnect, STALE_MS);
  }

  function connect() {
    const url = new URL('ws', location.href);
    url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
    connectionId += 1;
    const id = connectionId;
    lastActivity = Date.now();
    socket = new WebSocket(url);
    socket.onopen = () => loadTrails(id);
    socket.onmessage = (event) => {
      watchStale();
      lastActivity = Date.now();
      retryMs = 1000;
      applySnapshot(JSON.parse(event.data));
    };
    socket.onclose = disconnect;
    watchStale();
  }

  // A WebSocket does not expose the handshake status, so ask the API about the session.
  async function reconnect() {
    const id = connectionId;
    try {
      const response = await fetchMe({ signal: AbortSignal.timeout(SESSION_TIMEOUT_MS) });
      // A resume or unmount has taken over while this was waiting.
      if (id !== connectionId) return;
      if (response.status === 401) {
        onUnauthorized();
        return;
      }
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
    } catch (err) {
      console.warn('server unavailable:', err);
      if (id === connectionId) scheduleReconnect();
      return;
    }
    connect();
  }

  function scheduleReconnect() {
    retryTimer = setTimeout(reconnect, retryMs);
    retryMs = Math.min(retryMs * 2, MAX_RETRY_MS);
  }

  const resumeEvents = () => [[document, 'visibilitychange'], [window, 'pageshow'], [window, 'online']];

  // iOS suspends timers and sockets in the background, often without a close event.
  function resume(event) {
    if (document.visibilityState === 'hidden') return;
    const recent = Date.now() - lastActivity < RESUME_STALE_MS;
    // A network change can strand a socket that was receiving a moment ago.
    if (socket && recent && (event.type !== 'online' || socket.readyState === 0)) return;
    drop();
    retryMs = 1000;
    connect();
  }

  onMounted(() => {
    for (const [target, type] of resumeEvents()) target.addEventListener(type, resume);
    connect();
  });
  onBeforeUnmount(() => {
    for (const [target, type] of resumeEvents()) target.removeEventListener(type, resume);
    clearTimeout(retryTimer);
    closeSocket();
  });

  return { view, trailNotice, paintOnline };
}
