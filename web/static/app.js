'use strict';

const MAX_RETRY_MS = 30000;
// Snapshots arrive every second; silence this long means a dead connection.
const STALE_MS = 15000;

const connectionText = document.getElementById('connection');
const decoderText = document.getElementById('decoder');
const countText = document.getElementById('count');
const list = document.getElementById('list');
const logoutButton = document.getElementById('logout');
const logoutError = document.getElementById('logout-error');

const map = L.map('map').setView([0, 0], 2);
L.tileLayer('https://tile.openstreetmap.org/{z}/{x}/{y}.png', {
  maxZoom: 19,
  attribution: '&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors',
}).addTo(map);

const markers = new Map();
let centeredOnLocation = false;
let fittedToAircraft = false;
let retryMs = 1000;
let staleTimer;

function setStatus(element, text, ok) {
  element.textContent = text;
  element.classList.toggle('ok', ok);
  element.classList.toggle('bad', !ok);
}

function label(aircraft) {
  return aircraft.flight || aircraft.hex;
}

function altitude(aircraft) {
  if (aircraft.on_ground) return 'ground';
  return aircraft.altitude === undefined ? '–' : `${aircraft.altitude} ft`;
}

function speed(aircraft) {
  return aircraft.speed === undefined ? '–' : `${Math.round(aircraft.speed)} kt`;
}

function renderList(aircraft) {
  list.replaceChildren(...aircraft.map((item) => {
    const row = document.createElement('tr');
    for (const value of [label(item), altitude(item), speed(item)]) {
      row.insertCell().textContent = value;
    }
    return row;
  }));
}

function renderMarkers(aircraft) {
  const seen = new Set();
  for (const item of aircraft) {
    if (item.lat === undefined || item.lon === undefined) continue;
    seen.add(item.hex);
    let marker = markers.get(item.hex);
    if (!marker) {
      // Tooltip content must be a node: Leaflet treats strings as HTML.
      marker = L.marker([item.lat, item.lon])
        .bindTooltip(document.createElement('span'))
        .addTo(map);
      markers.set(item.hex, marker);
    } else {
      marker.setLatLng([item.lat, item.lon]);
    }
    const content = marker.getTooltip().getContent();
    content.textContent = `${label(item)} · ${altitude(item)} · ${speed(item)}`;
  }
  for (const [hex, marker] of markers) {
    if (!seen.has(hex)) {
      marker.remove();
      markers.delete(hex);
    }
  }
}

function centerMap(receiver) {
  if (receiver) {
    if (!centeredOnLocation) {
      map.setView([receiver.lat, receiver.lon], 8);
      centeredOnLocation = true;
    }
  } else if (!fittedToAircraft && markers.size > 0) {
    const points = Array.from(markers.values(), (marker) => marker.getLatLng());
    map.fitBounds(L.latLngBounds(points), { maxZoom: 9, padding: [30, 30] });
    fittedToAircraft = true;
  }
}

function render(snapshot) {
  const { ok, error } = snapshot.decoder;
  setStatus(decoderText, ok ? 'Decoder: OK' : `Decoder: ${error || 'unavailable'}`, ok);
  countText.textContent = snapshot.aircraft.length;
  renderList(snapshot.aircraft);
  renderMarkers(snapshot.aircraft);
  centerMap(snapshot.location);
}

function clearAircraft() {
  countText.textContent = '–';
  decoderText.textContent = 'Decoder: unknown';
  decoderText.classList.remove('ok', 'bad');
  renderList([]);
  renderMarkers([]);
}

function connect() {
  const url = new URL('ws', location.href);
  url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
  const socket = new WebSocket(url);

  const disconnect = () => {
    clearTimeout(staleTimer);
    socket.onmessage = null;
    socket.onclose = null;
    socket.close();
    clearAircraft();
    setStatus(connectionText, 'Disconnected, reconnecting…', false);
    reconnect();
  };
  const watch = () => {
    clearTimeout(staleTimer);
    staleTimer = setTimeout(disconnect, STALE_MS);
  };

  socket.onmessage = (event) => {
    watch();
    retryMs = 1000;
    setStatus(connectionText, 'Connected', true);
    render(JSON.parse(event.data));
  };
  socket.onclose = disconnect;
  watch();
}

// A WebSocket does not expose the handshake status, so ask the API about the session.
async function reconnect() {
  await new Promise((resolve) => setTimeout(resolve, retryMs));
  retryMs = Math.min(retryMs * 2, MAX_RETRY_MS);
  try {
    const response = await fetch('api/me');
    if (response.status === 401) {
      location.replace('login');
      return;
    }
    if (!response.ok) throw new Error(`HTTP ${response.status}`);
  } catch (err) {
    console.warn('server unavailable:', err);
    reconnect();
    return;
  }
  connect();
}

logoutButton.addEventListener('click', async () => {
  logoutError.textContent = '';
  try {
    const response = await fetch('api/logout', { method: 'POST' });
    if (!response.ok && response.status !== 401) throw new Error(`HTTP ${response.status}`);
    location.replace('login');
  } catch (err) {
    logoutError.textContent = `Logout failed: ${err.message}`;
  }
});

connect();
