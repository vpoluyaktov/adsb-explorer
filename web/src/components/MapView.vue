<script setup>
import L from 'leaflet';
import { onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { EMERGENCY_COLOR, aircraftColor, trailSegments } from '../altitude.js';
import { formatAltitude, formatSpeed, hasPosition, label } from '../lib.js';

const props = defineProps({
  view: { type: Object, required: true },
  selected: { type: String, default: undefined },
  inset: { type: Number, default: 0 },
});
const emit = defineEmits(['select']);

const RING_RADII_NM = [25, 50, 100, 150];
const SVG_NS = 'http://www.w3.org/2000/svg';
const PLANE_PATH = 'M0-11 2-8V-3L11 3V5L2 2V7L5 9.5V11L0 9.5-5 11V9.5L-2 7V2L-11 5V3L-2-3V-8Z';
const DOT_PATH = 'M0-6A6 6 0 1 1 0 6A6 6 0 1 1 0-6Z';

const container = ref();
const markers = new Map();
const trailLayers = new Map();
let map;
let renderer;
let rings;
let observer;
let ringsKey = '';
let userMoved = false;
let centeredOnReceiver = false;
let fittedToAircraft = false;

function createMarker(item) {
  const body = document.createElement('div');
  const svg = document.createElementNS(SVG_NS, 'svg');
  svg.setAttribute('viewBox', '-13 -13 26 26');
  svg.append(document.createElementNS(SVG_NS, 'path'));
  body.append(svg);
  const marker = L.marker([item.lat, item.lon], {
    icon: L.divIcon({ html: body, className: 'plane', iconSize: [44, 44] }),
    autoPanOnFocus: false,
  }).on('click', () => emit('select', item.hex)).addTo(map);
  // Tooltips stick after a tap, so only offer them to pointers that hover.
  // Tooltip content must be a node: Leaflet treats strings as HTML.
  if (window.matchMedia('(hover: hover)').matches) marker.bindTooltip(document.createElement('span'));
  return { marker, body, svg };
}

function renderMarkers() {
  const present = new Set();
  for (const item of props.view.aircraft.filter(hasPosition)) {
    present.add(item.hex);
    if (!markers.has(item.hex)) markers.set(item.hex, createMarker(item));
    const { marker, body, svg } = markers.get(item.hex);
    const selected = item.hex === props.selected;
    const hasTrack = item.track !== undefined;
    marker.setLatLng([item.lat, item.lon]);
    marker.setZIndexOffset((item.emergency ? 2000 : 0) + (selected ? 1000 : 0));
    svg.firstChild.setAttribute('d', hasTrack ? PLANE_PATH : DOT_PATH);
    svg.style.transform = hasTrack ? `rotate(${item.track}deg)` : '';
    body.style.setProperty('--c', aircraftColor(item));
    body.classList.toggle('emergency', Boolean(item.emergency));
    body.classList.toggle('selected', selected);
    marker.getTooltip()?.getContent().replaceChildren(
      `${label(item)} · ${formatAltitude(item)} · ${formatSpeed(item.speed)}`,
    );
  }
  for (const [hex, { marker }] of markers) {
    if (!present.has(hex)) {
      marker.remove();
      markers.delete(hex);
    }
  }
}

function drawTrail(group, points, selected, emergency) {
  group.clearLayers();
  const line = (latlngs, color, weight, opacity) => L.polyline(latlngs, {
    color, weight, opacity, renderer, interactive: false,
  }).addTo(group);
  if (selected) line(points.map((p) => [p.lat, p.lon]), '#ffffff', 9, 0.9);
  for (const { color, latlngs } of trailSegments(points)) {
    line(latlngs, emergency ? EMERGENCY_COLOR : color, selected ? 5 : 3, selected ? 1 : 0.65);
  }
}

function renderTrails() {
  const { trails, aircraft } = props.view;
  const emergencies = new Set(aircraft.filter((item) => item.emergency).map((item) => item.hex));
  for (const [hex, points] of trails) {
    if (!trailLayers.has(hex)) trailLayers.set(hex, { group: L.layerGroup().addTo(map), key: '' });
    const layer = trailLayers.get(hex);
    const selected = hex === props.selected;
    const emergency = emergencies.has(hex);
    const key = `${points.length},${points[0]?.t},${points[points.length - 1]?.t},${selected},${emergency}`;
    if (layer.key === key) continue;
    layer.key = key;
    drawTrail(layer.group, points, selected, emergency);
  }
  // Redrawn trails land on top, so lift the selected one again.
  trailLayers.get(props.selected)?.group.eachLayer((line) => line.bringToFront());
  for (const [hex, { group }] of trailLayers) {
    if (!trails.has(hex)) {
      group.remove();
      trailLayers.delete(hex);
    }
  }
}

function renderRings() {
  const { receiver } = props.view;
  const key = receiver ? `${receiver.lat},${receiver.lon}` : '';
  if (key === ringsKey) return;
  ringsKey = key;
  rings.clearLayers();
  if (!receiver) return;
  const center = [receiver.lat, receiver.lon];
  for (const radius of RING_RADII_NM) {
    const meters = radius * 1852;
    L.circle(center, {
      radius: meters, fill: false, weight: 1.5, color: '#8b5cf6', opacity: 0.7,
      dashArray: '4 6', interactive: false,
    }).addTo(rings);
    const text = document.createElement('span');
    text.textContent = `${radius} nm`;
    const north = receiver.lat + (meters / 6371000) * (180 / Math.PI);
    L.marker([north, receiver.lon], {
      icon: L.divIcon({ html: text, className: 'ring-label', iconSize: [52, 18] }),
      interactive: false,
      keyboard: false,
    }).addTo(rings);
  }
  L.circleMarker(center, {
    radius: 7, color: '#ffffff', weight: 3, fillColor: '#d6336c', fillOpacity: 1, interactive: false,
  }).addTo(rings);
}

// Centres once, and never after the user has touched the map.
function centerMap() {
  if (userMoved) return;
  const { receiver } = props.view;
  if (receiver) {
    if (!centeredOnReceiver) {
      map.setView([receiver.lat, receiver.lon], 8);
      centeredOnReceiver = true;
    }
  } else if (!fittedToAircraft && markers.size > 0) {
    const points = Array.from(markers.values(), ({ marker }) => marker.getLatLng());
    map.fitBounds(L.latLngBounds(points), { maxZoom: 9, padding: [30, 30] });
    fittedToAircraft = true;
  }
}

function render() {
  renderRings();
  renderTrails();
  renderMarkers();
  centerMap();
}

const touched = () => { userMoved = true; };
const applyInset = () => container.value.style.setProperty('--inset', `${props.inset}px`);

onMounted(() => {
  map = L.map(container.value, { zoomControl: false }).setView([0, 0], 2);
  L.control.zoom({ position: 'topright' }).addTo(map);
  L.tileLayer('https://tile.openstreetmap.org/{z}/{x}/{y}.png', {
    maxZoom: 19,
    attribution: '&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors',
  }).addTo(map);
  renderer = L.canvas({ padding: 0.5 });
  rings = L.layerGroup().addTo(map);
  for (const type of ['pointerdown', 'wheel', 'keydown']) {
    container.value.addEventListener(type, touched, { passive: true });
  }
  observer = new ResizeObserver(() => map.invalidateSize());
  observer.observe(container.value);
  applyInset();
  render();
});
onBeforeUnmount(() => {
  observer.disconnect();
  map.remove();
});
watch(() => [props.view, props.selected], render);
watch(() => props.inset, applyInset);
</script>

<template>
  <div ref="container" class="map"></div>
</template>
