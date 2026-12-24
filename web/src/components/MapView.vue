<script setup>
import L from 'leaflet';
import { onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { colorOf } from '../colors.js';
import { gridColors } from '../grid.js';
import {
  circleBounds, fitRadiusNm, formatAltitude, formatSpeed, hasPosition, label, visibleTrails,
} from '../lib.js';
// Time to cross from an aircraft to its label.
const LABEL_LINGER_MS = 200;

const props = defineProps({
  view: { type: Object, required: true },
  selected: { type: String, default: undefined },
  // Whether the street map is shown.
  tiles: { type: Boolean, default: true },
  inset: { type: Number, default: 0 },
  farthestNm: { type: Number, default: undefined },
  // Height at the bottom that auto-zoom keeps clear.
  covered: { type: Number, default: 0 },
});
const emit = defineEmits(['select']);

const RING_RADII_NM = [5, 10, 25, 50, 100, 150];
// A ring smaller than this on screen has no room for its label.
const MIN_LABEL_RADIUS_PX = 24;
const SVG_NS = 'http://www.w3.org/2000/svg';
const PLANE_PATH = 'M0-11 2-8V-3L11 3V5L2 2V7L5 9.5V11L0 9.5-5 11V9.5L-2 7V2L-11 5V3L-2-3V-8Z';
const DOT_PATH = 'M0-6A6 6 0 1 1 0 6A6 6 0 1 1 0-6Z';

const container = ref();
const markers = new Map();
const trailLayers = new Map();
let map;
let streets;
let grid;
const darkQuery = window.matchMedia('(prefers-color-scheme: dark)');
let renderer;
let rings;
let observer;
let ringsKey = '';
let ringLabels = [];
let fitKey = '';
let moving = false;
let userMoved = false;
let centeredOnReceiver = false;
let fittedToAircraft = false;

// A hover label that can be clicked: it stays open while the pointer moves onto it.
function bindLabel(marker, hex) {
  marker.bindTooltip(document.createElement('span'), { interactive: true });
  marker.off('mouseout', marker.closeTooltip, marker);
  let timer;
  const stay = () => clearTimeout(timer);
  const leave = () => {
    stay();
    timer = setTimeout(() => marker.closeTooltip(), LABEL_LINGER_MS);
  };
  marker.on('mouseover', stay).on('mouseout', leave).on('remove', stay);
  marker.on('tooltipopen', ({ tooltip }) => {
    const element = tooltip.getElement();
    element.onmouseenter = stay;
    element.onmouseleave = leave;
    // Not through Leaflet, which closes a hover label before its click would arrive.
    element.onclick = (event) => {
      L.DomEvent.stopPropagation(event);
      // The click that ends a drag is not a selection.
      if (!map.dragging.moved()) emit('select', hex);
    };
  });
}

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
  if (window.matchMedia('(hover: hover)').matches) bindLabel(marker, item.hex);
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
    body.style.setProperty('--c', colorOf(props.view.colors, item));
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

// A white casing sets the trail off from a dark ground, and marks the selected one.
function drawTrail(group, points, selected, color) {
  group.clearLayers();
  const latlngs = points.map((p) => [p.lat, p.lon]);
  const line = (stroke, weight, opacity) => L.polyline(latlngs, {
    color: stroke, weight, opacity, renderer, interactive: false,
  }).addTo(group);
  if (selected) line('#ffffff', 9, 0.9);
  else if (darkQuery.matches) line('#ffffff', 5, 0.55);
  line(color, selected ? 5 : 3, selected || darkQuery.matches ? 1 : 0.75);
}

function renderTrails() {
  const { aircraft, colors } = props.view;
  const trails = visibleTrails(props.view.trails, aircraft);
  const items = new Map(aircraft.map((item) => [item.hex, item]));
  for (const [hex, points] of trails) {
    if (!trailLayers.has(hex)) trailLayers.set(hex, { group: L.layerGroup().addTo(map), key: '' });
    const layer = trailLayers.get(hex);
    const selected = hex === props.selected;
    const color = colorOf(colors, items.get(hex));
    const key = [points.length, points[0]?.t, points[points.length - 1]?.t, selected, color,
      darkQuery.matches].join();
    if (layer.key === key) continue;
    layer.key = key;
    drawTrail(layer.group, points, selected, color);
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
  ringLabels = [];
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
    const marker = L.marker([north, receiver.lon], {
      icon: L.divIcon({ html: text, className: 'ring-label', iconSize: [52, 18] }),
      interactive: false,
      keyboard: false,
    }).addTo(rings);
    ringLabels.push({ marker, meters });
  }
  L.circleMarker(center, {
    radius: 7, color: '#ffffff', weight: 3, fillColor: '#d6336c', fillOpacity: 1, interactive: false,
  }).addTo(rings);
  showRingLabels();
}

function showRingLabels() {
  const { receiver } = props.view;
  if (!receiver) return;
  // Web Mercator ground resolution at the receiver.
  const metersPerPixel = (40075016.7 * Math.cos((receiver.lat * Math.PI) / 180))
    / (256 * 2 ** map.getZoom());
  for (const { marker, meters } of ringLabels) {
    marker.setOpacity(meters / metersPerPixel < MIN_LABEL_RADIUS_PX ? 0 : 1);
  }
}

// Marks a move as ours, so that it does not count as the user's.
function move(change) {
  moving = true;
  change();
  moving = false;
}

// Fits the record distance, again whenever it or the free space changes.
function fitRecord(receiver, radius) {
  const size = map.getSize();
  const key = `${receiver.lat},${receiver.lon},${radius},${props.covered},${size.x},${size.y}`;
  if (key === fitKey || !size.x || !size.y) return;
  fitKey = key;
  move(() => map.fitBounds(circleBounds(receiver, radius), {
    paddingTopLeft: [12, props.covered ? 32 : 12],
    paddingBottomRight: [12, props.covered + 12],
    animate: false,
  }));
}

// Never moves the map after the user has panned or zoomed it.
function centerMap() {
  if (userMoved) return;
  const { receiver } = props.view;
  const radius = fitRadiusNm(props.farthestNm);
  if (receiver && radius) {
    fitRecord(receiver, radius);
  } else if (receiver) {
    if (!centeredOnReceiver) {
      move(() => map.setView([receiver.lat, receiver.lon], 8, { animate: false }));
      centeredOnReceiver = true;
    }
  } else if (!fittedToAircraft && markers.size > 0) {
    const points = Array.from(markers.values(), ({ marker }) => marker.getLatLng());
    move(() => map.fitBounds(L.latLngBounds(points), {
      maxZoom: 9, padding: [30, 30], animate: false,
    }));
    fittedToAircraft = true;
  }
}

function render() {
  renderRings();
  renderTrails();
  renderMarkers();
  centerMap();
}

// Exactly one of the street map and the grid is on the map.
function applyGround() {
  const [wanted, other] = props.tiles ? [streets, grid] : [grid, streets];
  other.remove();
  wanted.addTo(map);
  container.value.parentElement.classList.toggle('plain', !props.tiles);
}

// Grid tiles are drawn here: a line along two edges and two through the middle.
function createGrid() {
  const layer = L.gridLayer({ pane: 'grid', maxZoom: 19 });
  layer.createTile = () => {
    const tile = document.createElement('canvas');
    const ratio = Math.min(3, window.devicePixelRatio || 1);
    tile.width = 256 * ratio;
    tile.height = 256 * ratio;
    const context = tile.getContext('2d');
    const colors = gridColors(darkQuery.matches);
    context.scale(ratio, ratio);
    context.fillStyle = colors.background;
    context.fillRect(0, 0, 256, 256);
    context.fillStyle = colors.line;
    for (const at of [0, 128]) {
      context.fillRect(at, 0, 1, 256);
      context.fillRect(0, at, 256, 1);
    }
    return tile;
  };
  return layer;
}

const redrawGrid = () => grid.redraw();

// Back to the initial view, with auto zoom on again.
function reset() {
  userMoved = false;
  fitKey = '';
  centeredOnReceiver = false;
  fittedToAircraft = false;
  centerMap();
}

const touched = () => { if (!moving) userMoved = true; };
// Arrow keys pan without a drag; zoom keys are caught by zoomstart.
const pressed = (event) => { if (event.key.startsWith('Arrow')) userMoved = true; };
const applyInset = () => container.value.style.setProperty('--inset', `${props.inset}px`);

onMounted(() => {
  map = L.map(container.value, { zoomControl: false, zoomSnap: 0.25, maxZoom: 19 })
    .setView([0, 0], 2);
  // Leaves room for the OpenStreetMap credit on one line.
  map.attributionControl.setPrefix(false);
  // Its own pane, so that the dark mode filter on street tiles leaves the grid alone.
  map.createPane('grid').style.zIndex = 200;
  L.control.zoom({ position: 'topright' }).addTo(map);
  streets = L.tileLayer('https://tile.openstreetmap.org/{z}/{x}/{y}.png', {
    maxZoom: 19,
    attribution: '&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors',
  });
  grid = createGrid();
  applyGround();
  darkQuery.addEventListener('change', redrawGrid);
  renderer = L.canvas({ padding: 0.5 });
  rings = L.layerGroup().addTo(map);
  map.on('dragstart zoomstart', touched);
  map.on('zoomend', showRingLabels);
  container.value.addEventListener('keydown', pressed);
  observer = new ResizeObserver(() => {
    map.invalidateSize();
    centerMap();
  });
  observer.observe(container.value);
  applyInset();
  render();
});
onBeforeUnmount(() => {
  darkQuery.removeEventListener('change', redrawGrid);
  observer.disconnect();
  map.remove();
});
watch(() => [props.view, props.selected], render);
watch(() => [props.farthestNm, props.covered], centerMap);
watch(() => props.inset, applyInset);
watch(() => props.tiles, applyGround);

defineExpose({ reset });
</script>

<template>
  <div ref="container" class="map"></div>
</template>
