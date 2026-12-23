import {
  bearingDeg, defaultSort, distanceNm, emergencyMeaning, extendTrails, formatAltitude,
  formatDegrees, formatDistance, formatPosition, formatSeen, formatSignal, formatSpeed,
  formatText, formatVertRate, hasPosition, label, mergeTrails, pruneTrails, sortAircraft,
  toggleSort,
} from './lib.js';

const MAX_RETRY_MS = 30000;
// Snapshots arrive every second; silence this long means a dead connection.
const STALE_MS = 15000;
const RING_RADII_NM = [25, 50, 100, 150];
const SVG_NS = 'http://www.w3.org/2000/svg';
const PLANE_PATH = 'M0-11 2-8V-3L11 3V5L2 2V7L5 9.5V11L0 9.5-5 11V9.5L-2 7V2L-11 5V3L-2-3V-8Z';
const DOT_PATH = 'M0-5A5 5 0 1 1 0 5A5 5 0 1 1 0-5Z';
const DETAILS = [
  ['Callsign', (a) => formatText(a.flight)],
  ['Hex', (a) => a.hex],
  ['Squawk', (a) => formatText(a.squawk)],
  ['Altitude', (a) => formatAltitude(a)],
  ['Ground speed', (a) => formatSpeed(a.speed)],
  ['Track', (a) => formatDegrees(a.track)],
  ['Vertical rate', (a) => formatVertRate(a.vert_rate)],
  ['Position', (a) => formatPosition(a)],
  ['Distance', (a, receiver) => formatDistance(distanceNm(receiver, a))],
  ['Bearing', (a, receiver) => formatDegrees(bearingDeg(receiver, a))],
  ['Signal', (a) => formatSignal(a.rssi)],
  ['Messages', (a) => formatText(a.messages)],
  ['Last seen', (a) => formatSeen(a.seen)],
];

const element = (id) => document.getElementById(id);
const connectionText = element('connection');
const decoderText = element('decoder');
const countText = element('count');
const list = element('list');
const headers = document.querySelectorAll('th[data-sort]');
const banner = element('emergency');
const panel = element('details');
const panelTitle = element('details-title');
const panelStatus = element('details-status');
const notice = element('notice');
const logoutError = element('logout-error');

const map = L.map('map').setView([0, 0], 2);
L.tileLayer('https://tile.openstreetmap.org/{z}/{x}/{y}.png', {
  maxZoom: 19,
  attribution: '&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors',
}).addTo(map);
const rings = L.layerGroup().addTo(map);
const trailLayer = L.layerGroup().addTo(map);

const markers = new Map();
const rows = new Map();
const trailLines = new Map();
let trails = new Map();
let aircraft = [];
let receiver;
let ringsKey = '';
let userSort;
let selectedHex;
let selectedLast;
let connected = false;
let connectionId = 0;
let snapshotTime;
let snapshotReceived;
let userMovedMap = false;
let centeredOnLocation = false;
let fittedToAircraft = false;
let retryMs = 1000;
let staleTimer;

for (const type of ['pointerdown', 'wheel', 'keydown']) {
  map.getContainer().addEventListener(type, () => { userMovedMap = true; }, { passive: true });
}

const detailValues = DETAILS.map(([name]) => {
  const term = document.createElement('dt');
  term.textContent = name;
  const value = document.createElement('dd');
  element('details-list').append(term, value);
  return value;
});

function setText(node, text) {
  if (node.textContent !== text) node.textContent = text;
}

function setStatus(node, text, ok) {
  node.textContent = text;
  node.classList.toggle('ok', ok);
  node.classList.toggle('bad', !ok);
}

function select(hex) {
  selectedHex = hex;
  selectedLast = aircraft.find((item) => item.hex === hex);
  render();
}

function createMarker(item) {
  const svg = document.createElementNS(SVG_NS, 'svg');
  svg.setAttribute('viewBox', '-12 -12 24 24');
  svg.append(document.createElementNS(SVG_NS, 'path'));
  const marker = L.marker([item.lat, item.lon], {
    icon: L.divIcon({ html: svg, className: 'plane', iconSize: [24, 24] }),
    autoPanOnFocus: false,
  })
    // Tooltip content must be a node: Leaflet treats strings as HTML.
    .bindTooltip(document.createElement('span'))
    .on('click', () => select(item.hex))
    .addTo(map);
  return { marker, svg };
}

function renderMarkers() {
  const present = new Set();
  for (const item of aircraft.filter(hasPosition)) {
    present.add(item.hex);
    if (!markers.has(item.hex)) markers.set(item.hex, createMarker(item));
    const { marker, svg } = markers.get(item.hex);
    const selected = item.hex === selectedHex;
    const hasTrack = item.track !== undefined;
    marker.setLatLng([item.lat, item.lon]);
    marker.setZIndexOffset((item.emergency ? 2000 : 0) + (selected ? 1000 : 0));
    svg.firstChild.setAttribute('d', hasTrack ? PLANE_PATH : DOT_PATH);
    svg.style.transform = hasTrack ? `rotate(${item.track}deg)` : '';
    marker.getElement().classList.toggle('emergency', Boolean(item.emergency));
    marker.getElement().classList.toggle('selected', selected);
    marker.getTooltip().getContent().textContent = `${label(item)} · ${formatAltitude(item)} · ${formatSpeed(item.speed)}`;
  }
  for (const [hex, { marker }] of markers) {
    if (!present.has(hex)) {
      marker.remove();
      markers.delete(hex);
    }
  }
}

function renderTrails() {
  const emergencies = new Set(aircraft.filter((item) => item.emergency).map((item) => item.hex));
  for (const [hex, points] of trails) {
    if (!trailLines.has(hex)) {
      trailLines.set(hex, L.polyline([], { interactive: false }).addTo(trailLayer));
    }
    const line = trailLines.get(hex);
    const selected = hex === selectedHex;
    line.setLatLngs(points.map((point) => [point.lat, point.lon]));
    line.setStyle({
      color: emergencies.has(hex) ? '#b3261e' : '#2463b0',
      weight: selected ? 4 : 2,
      opacity: selected ? 1 : 0.4,
    });
    if (selected) line.bringToFront();
  }
  for (const [hex, line] of trailLines) {
    if (!trails.has(hex)) {
      line.remove();
      trailLines.delete(hex);
    }
  }
}

function renderRings() {
  const key = receiver ? `${receiver.lat},${receiver.lon}` : '';
  if (key === ringsKey) return;
  ringsKey = key;
  rings.clearLayers();
  if (!receiver) return;
  const center = [receiver.lat, receiver.lon];
  for (const radius of RING_RADII_NM) {
    const meters = radius * 1852;
    L.circle(center, {
      radius: meters, fill: false, weight: 1, color: '#5b6775', interactive: false,
    }).addTo(rings);
    const text = document.createElement('span');
    text.textContent = `${radius} nm`;
    const north = receiver.lat + (meters / 6371000) * (180 / Math.PI);
    L.marker([north, receiver.lon], {
      icon: L.divIcon({ html: text, className: 'ring-label', iconSize: [48, 16] }),
      interactive: false,
      keyboard: false,
    }).addTo(rings);
  }
  L.circleMarker(center, {
    radius: 5, color: '#1c2430', fillOpacity: 1, interactive: false,
  }).addTo(rings);
}

function createRow(hex) {
  const row = document.createElement('tr');
  row.tabIndex = 0;
  for (let i = 0; i < headers.length; i += 1) row.insertCell();
  row.addEventListener('click', () => select(hex));
  row.addEventListener('keydown', (event) => {
    if (event.key !== 'Enter' && event.key !== ' ') return;
    event.preventDefault();
    select(hex);
  });
  return row;
}

function renderTable() {
  const sort = userSort || defaultSort(receiver);
  const focused = document.activeElement;
  const sorted = sortAircraft(aircraft, sort, receiver);
  sorted.forEach((item, index) => {
    if (!rows.has(item.hex)) rows.set(item.hex, createRow(item.hex));
    const row = rows.get(item.hex);
    // Same order as the column headers.
    [
      label(item),
      formatAltitude(item),
      formatSpeed(item.speed),
      formatDistance(distanceNm(receiver, item)),
      formatText(item.squawk),
      formatSeen(item.seen),
    ].forEach((value, column) => setText(row.cells[column], value));
    row.classList.toggle('emergency', Boolean(item.emergency));
    row.setAttribute('aria-selected', String(item.hex === selectedHex));
    if (list.children[index] !== row) list.insertBefore(row, list.children[index] || null);
  });
  const present = new Set(sorted.map((item) => item.hex));
  for (const [hex, row] of rows) {
    if (!present.has(hex)) {
      row.remove();
      rows.delete(hex);
    }
  }
  // Moving a row drops its focus.
  if (focused && focused !== document.activeElement && list.contains(focused)) {
    focused.focus({ preventScroll: true });
  }
  for (const header of headers) {
    let order = 'none';
    if (header.dataset.sort === sort.key) order = sort.direction > 0 ? 'ascending' : 'descending';
    header.setAttribute('aria-sort', order);
  }
}

function renderBanner() {
  const messages = aircraft.filter((item) => item.emergency).map((item) => (
    `${label(item)}: squawk ${formatText(item.squawk)}, ${emergencyMeaning(item) || item.emergency}.`
  ));
  banner.hidden = messages.length === 0;
  setText(element('emergency-text'), messages.join(' '));
}

function renderDetails() {
  panel.hidden = !selectedHex;
  if (!selectedHex) return;
  const current = aircraft.find((item) => item.hex === selectedHex);
  if (current) selectedLast = current;
  const item = selectedLast || { hex: selectedHex };
  setText(panelTitle, label(item));
  let status = '';
  if (!current) status = connected ? 'Signal lost. Showing last received values.' : 'Disconnected. Showing last received values.';
  setText(panelStatus, status);
  DETAILS.forEach(([, value], i) => setText(detailValues[i], value(item, receiver)));
}

function render() {
  countText.textContent = connected ? aircraft.length : '–';
  renderRings();
  renderMarkers();
  renderTrails();
  renderTable();
  renderBanner();
  renderDetails();
}

function centerMap() {
  if (userMovedMap) return;
  if (receiver) {
    if (!centeredOnLocation) {
      map.setView([receiver.lat, receiver.lon], 8);
      centeredOnLocation = true;
    }
  } else if (!fittedToAircraft && markers.size > 0) {
    const points = Array.from(markers.values(), ({ marker }) => marker.getLatLng());
    map.fitBounds(L.latLngBounds(points), { maxZoom: 9, padding: [30, 30] });
    fittedToAircraft = true;
  }
}

// Server time in Unix seconds, estimated while the decoder is not reporting it.
function serverNow() {
  return snapshotTime + (Date.now() - snapshotReceived) / 1000;
}

function applySnapshot(snapshot) {
  const { ok, error } = snapshot.decoder;
  setStatus(decoderText, ok ? 'Decoder: OK' : `Decoder: ${error || 'unavailable'}`, ok);
  connected = true;
  aircraft = snapshot.aircraft;
  receiver = snapshot.location;
  if (ok) {
    snapshotTime = Date.parse(snapshot.now) / 1000;
    snapshotReceived = Date.now();
    extendTrails(trails, aircraft, snapshotTime);
  } else if (snapshotTime !== undefined) {
    pruneTrails(trails, serverNow());
  }
  render();
  centerMap();
}

function markDisconnected() {
  connected = false;
  aircraft = [];
  trails = new Map();
  snapshotTime = undefined;
  decoderText.textContent = 'Decoder: unknown';
  decoderText.classList.remove('ok', 'bad');
  setStatus(connectionText, 'Disconnected, reconnecting…', false);
  render();
}

async function loadTrails(id) {
  try {
    const response = await fetch('api/trails');
    if (response.status === 401) {
      location.replace('login');
      return;
    }
    if (!response.ok) throw new Error(`HTTP ${response.status}`);
    const body = await response.json();
    if (id !== connectionId) return;
    const newest = Object.values(body.trails).flatMap((points) => points.slice(-1))
      .reduce((max, point) => Math.max(max, point.t), 0);
    trails = mergeTrails(body.trails, trails, snapshotTime === undefined ? newest : serverNow());
    notice.textContent = '';
    renderTrails();
  } catch (err) {
    console.warn('loading trails failed:', err);
    if (id === connectionId) notice.textContent = `Earlier trails unavailable: ${err.message}`;
  }
}

function connect() {
  const url = new URL('ws', location.href);
  url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
  const socket = new WebSocket(url);
  connectionId += 1;
  const id = connectionId;

  const disconnect = () => {
    clearTimeout(staleTimer);
    socket.onopen = null;
    socket.onmessage = null;
    socket.onclose = null;
    socket.close();
    connectionId += 1;
    markDisconnected();
    reconnect();
  };
  const watch = () => {
    clearTimeout(staleTimer);
    staleTimer = setTimeout(disconnect, STALE_MS);
  };

  socket.onopen = () => loadTrails(id);
  socket.onmessage = (event) => {
    watch();
    retryMs = 1000;
    setStatus(connectionText, 'Connected', true);
    applySnapshot(JSON.parse(event.data));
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

for (const header of headers) {
  header.querySelector('button').addEventListener('click', () => {
    userSort = toggleSort(userSort || defaultSort(receiver), header.dataset.sort);
    renderTable();
  });
}

function closeDetails() {
  const row = rows.get(selectedHex);
  const hadFocus = panel.contains(document.activeElement);
  select(undefined);
  if (hadFocus && row) row.focus();
}

element('details-close').addEventListener('click', closeDetails);
document.addEventListener('keydown', (event) => {
  if (event.key === 'Escape' && selectedHex) closeDetails();
});

element('logout').addEventListener('click', async () => {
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
