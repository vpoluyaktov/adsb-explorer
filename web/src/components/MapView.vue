<script setup>
import L from 'leaflet';
import { onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { colorOf } from '../colors.js';
import { gridColors } from '../grid.js';
import {
  fitLabels, fitOwnLabels, flipsLeft, LABEL_MARGIN_PX, labelText, pickLabel,
  placeLabel, symbolBox,
  thinLabels,
} from '../labels.js';
import { controlRects, labelSizer } from '../labelRoom.js';
import { pickNearest } from '../map3d/math.js';
import {
  circleBounds, fitRadiusNm, hasPosition,
} from '../lib.js';
import { headingOf } from '../direction.js';
import { onlineLook, onlineRuns, ownLook, ownRuns } from '../join.js';
import { creditHtml, sourceOf } from '../online.js';
import {
  AIRCRAFT_PX, RING_SHARE, flatAircraftPx,
} from '../map3d/math.js';
import {
  forgetView, loadView, onLeave, saveView,
} from '../prefs.js';
import {
  gapAnchor, gapText, keepWithin, PROXIMITY_COLOR,
} from '../proximity.js';
import { smoothPath } from '../smooth.js';
import { knownRegistrations } from '../types.js';
// Time to cross from an aircraft to its thinned-out label.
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
  // A past flight to show instead of live aircraft; see flightDrawing.
  flight: { type: Object, default: undefined },
  // Aircraft close to each other, closest first.
  pairs: { type: Array, required: true },
  // Aircraft only known online, drawn apart: no trail, pair or part in the framing.
  online: { type: Array, default: () => [] },
  // Whether the map credit names the online source.
  credit: { type: Boolean, default: false },
  // The phone layout draws aircraft larger.
  // Whether this view is the one shown.
  active: { type: Boolean, default: true },
  phone: { type: Boolean, default: false },
  // The online service, whose name is given.
  source: { type: Object, default: () => sourceOf() },
});
const emit = defineEmits(['select', 'moved']);

const RING_RADII_NM = [5, 10, 25, 50, 100, 150];
// A ring smaller than this on screen has no room for its label.
const MIN_LABEL_RADIUS_PX = 24;
const SVG_NS = 'http://www.w3.org/2000/svg';
// An airliner of 24 units span, nose up, its middle at the origin, where it turns.
const PLANE_PATH = 'M0 -12.5C.9 -12.5 1.55 -10.8 1.55 -8.2L1.55 -3.4L2.7 -2.4L2.7 -3.2'
  + 'C2.7 -4.1 4.1 -4.1 4.1 -3.2L4.1 -1.5L11.9 3.2L11.9 4.3L4.6 2.1L1.55 2.2L1.55 3.8'
  + 'C1.55 5.6 1.35 6.8 1.15 8.1L4.6 10.9L4.6 11.9L.7 11C.55 11.6 .25 12.2 0 12.5'
  + 'C-.25 12.2 -.55 11.6 -.7 11L-4.6 11.9L-4.6 10.9L-1.15 8.1'
  + 'C-1.35 6.8 -1.55 5.6 -1.55 3.8L-1.55 2.2L-4.6 2.1L-11.9 4.3L-11.9 3.2L-4.1 -1.5'
  + 'L-4.1 -3.2C-4.1 -4.1 -2.7 -4.1 -2.7 -3.2L-2.7 -2.4L-1.55 -3.4L-1.55 -8.2'
  + 'C-1.55 -10.8 -.9 -12.5 0 -12.5Z';
const DOT_PATH = 'M0-6A6 6 0 1 1 0 6A6 6 0 1 1 0-6Z';
// Half the length of an own aircraft in CSS pixels, by the same rule as in 3D.
let half = AIRCRAFT_PX;

const container = ref();
const markers = new Map();
const onlineMarkers = new Map();
// All online trails as one line, and one casing on a dark ground, in a canvas of their own
// below the own trails.
let onlineTrail;
let onlineTrailKey = [];
let onlineRenderer;
// An own aircraft this close to a tap wins over an online one.
const OWN_FIRST_PX = 24;
// Tooltips stick after a tap, so only pointers that hover reveal thinned-out labels.
const hovering = window.matchMedia('(hover: hover)').matches;
// Where the shown labels are, in the order they are stacked.
let labelBoxes = [];
let onlineBoxes = [];
let onlineMemory = new Map();
let ownMemory = new Map();
const sizeOfLabel = labelSizer();
const trailLayers = new Map();
const pairLayers = new Map();
let flightLayer;
// The labels at the ends of a past flight.
let endLabels = [];
// The live framing, to return to after a past flight.
let liveFraming;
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
const userMoved = ref(false);
watch(userMoved, (value) => emit('moved', value), { immediate: true });
let centeredOnReceiver = false;
let fittedToAircraft = false;
// Whether the user's latest movement still has to be saved.
let unsaved = false;
let stopLeaving;

// Only the user's own view of the live map is remembered.
function remember() {
  if (!unsaved || props.flight) return;
  unsaved = false;
  const { lat, lng } = map.getCenter().wrap();
  saveView('2d', { lat, lon: lng, zoom: map.getZoom() });
}

function userMove() {
  userMoved.value = true;
  if (!props.flight && !props.view.replay) unsaved = true;
}

// Shows a thinned-out label while the pointer is on the aircraft or on the label.
function reveal(entry, on) {
  clearTimeout(entry.timer);
  const change = () => {
    entry.hovered = on;
    showLabel(entry);
  };
  if (on) change();
  else entry.timer = setTimeout(change, LABEL_LINGER_MS);
}

function showLabel({ text, hovered, shown }) {
  // Never 'visible', which would show through while the 2D map is hidden.
  text.style.visibility = shown || hovered ? 'inherit' : 'hidden';
  text.style.zIndex = hovered && !shown ? 1 : '';
}

// The click that ends a drag does not arrive: Leaflet holds it back.
function choose(event, hex) {
  const point = map.mouseEventToContainerPoint(event.originalEvent);
  // A label wins over an aircraft behind it.
  const nearOwn = () => pickNearest(Array.from(markers, ([own, { marker }]) => (
    { hex: own, ...map.latLngToContainerPoint(marker.getLatLng()) })), point, OWN_FIRST_PX);
  // The margin of an online label does not take a click on an own aircraft.
  emit('select', pickLabel(labelBoxes, point, LABEL_MARGIN_PX)
    ?? pickLabel(onlineBoxes, point, onlineMarkers.has(hex) ? LABEL_MARGIN_PX : 0)
    ?? (onlineMarkers.has(hex) ? nearOwn() : undefined) ?? hex);
}

function createMarker(item) {
  const body = document.createElement('div');
  const svg = document.createElementNS(SVG_NS, 'svg');
  svg.setAttribute('viewBox', '-13 -13 26 26');
  svg.append(document.createElementNS(SVG_NS, 'path'));
  body.append(svg);
  const position = [item.lat, item.lon];
  const marker = L.marker(position, {
    icon: L.divIcon({ html: body, className: 'plane', iconSize: [44, 44] }),
    autoPanOnFocus: false,
  }).on('click', (event) => choose(event, item.hex)).addTo(map);
  // The label is a marker of its own, so that it moves and zooms with the map.
  const text = document.createElement('span');
  text.className = 'plane-label';
  const tag = L.marker(position, {
    icon: L.divIcon({ html: text, className: 'label-anchor', iconSize: [0, 0] }),
    pane: 'labels',
    keyboard: false,
    autoPanOnFocus: false,
  }).on('click', (event) => choose(event, item.hex)).addTo(map);
  const entry = {
    marker, tag, body, svg, text, size: { width: 0, height: 0 },
  };
  if (hovering) {
    for (const layer of [marker, tag]) {
      layer.on('mouseover', () => reveal(entry, true)).on('mouseout', () => reveal(entry, false));
    }
  }
  return entry;
}

function removeMarker({ marker, tag, timer }) {
  clearTimeout(timer);
  marker.remove();
  tag.remove();
}

// One marker each, its label a child that shows on hover.
function createOnline(item) {
  const body = document.createElement('div');
  const svg = document.createElementNS(SVG_NS, 'svg');
  svg.setAttribute('viewBox', '-13 -13 26 26');
  svg.append(document.createElementNS(SVG_NS, 'path'));
  const text = document.createElement('span');
  text.className = 'plane-label online';
  body.append(svg, text);
  const marker = L.marker([item.lat, item.lon], {
    icon: L.divIcon({ html: body, className: 'plane online', iconSize: [32, 32] }),
    autoPanOnFocus: false,
  }).on('click', (event) => choose(event, item.hex))
    .on('mouseover', () => text.classList.toggle('flip', flipsLeft(
      map.latLngToContainerPoint(marker.getLatLng()),
      { width: text.offsetWidth, height: text.offsetHeight }, map.getSize().x, half + 5)))
    .addTo(map);
  return { marker, body, svg, text };
}

function removeOnline({ marker, tag }) {
  marker.remove();
  tag?.remove();
}

// The label of the chosen one is placed with those of the own aircraft, which make way.
function tagOnline(entry, item, selected) {
  if (!selected) {
    entry.tag?.remove();
    entry.tag = undefined;
    return;
  }
  if (!entry.tag) {
    entry.label = document.createElement('span');
    entry.label.className = 'plane-label online selected';
    entry.tag = L.marker([item.lat, item.lon], {
      icon: L.divIcon({ html: entry.label, className: 'label-anchor', iconSize: [0, 0] }),
      pane: 'labels', keyboard: false, autoPanOnFocus: false,
    }).on('click', (event) => choose(event, item.hex)).addTo(map);
  }
  entry.tag.setLatLng([item.lat, item.lon]);
  entry.label.textContent = labelText(item);
  entry.label.classList.toggle('emergency', Boolean(item.emergency));
}

// Touches a marker only when its data or its selection changed.
function renderOnline() {
  const present = new Set();
  for (const item of props.online) {
    present.add(item.hex);
    if (!onlineMarkers.has(item.hex)) onlineMarkers.set(item.hex, createOnline(item));
    const entry = onlineMarkers.get(item.hex);
    const selected = item.hex === props.selected;
    const color = colorOf(props.view.colors, item);
    if (entry.item === item && entry.selected === selected && entry.color === color) continue;
    entry.color = color;
    entry.item = item;
    entry.selected = selected;
    const { marker, body, svg, text } = entry;
    marker.setLatLng([item.lat, item.lon]);
    // Under every own aircraft.
    marker.setZIndexOffset(selected ? 500 : -10000);
    const heading = headingOf(item);
    svg.firstChild.setAttribute('d', heading === undefined ? DOT_PATH : PLANE_PATH);
    svg.style.transform = heading === undefined ? '' : `rotate(${heading}deg)`;
    body.style.setProperty('--c', color);
    body.classList.toggle('selected', selected);
    text.textContent = labelText(item);
    text.classList.toggle('emergency', Boolean(item.emergency));
    tagOnline(entry, item, selected);
  }
  for (const [hex, entry] of onlineMarkers) {
    if (!present.has(hex)) {
      removeOnline(entry);
      onlineMarkers.delete(hex);
    }
  }
}

function removeOnlineTrail() {
  onlineTrail?.remove();
  onlineTrail = undefined;
}

function renderOnlineTrails() {
  const { trails: own, aircraft, colors } = props.view;
  const looks = onlineLook(own, aircraft, props.online);
  const painted = looks.map((look) => colorOf(colors, look));
  const key = [darkQuery.matches, ...painted, ...looks.map(({ trail }) => trail)];
  if (key.length === onlineTrailKey.length && key.every((part, i) => part === onlineTrailKey[i])) {
    return;
  }
  onlineTrailKey = key;
  removeOnlineTrail();
  if (!looks.length) return;
  if (!onlineRenderer) {
    map.createPane('onlineTrails').style.zIndex = 390;
    onlineRenderer = L.canvas({ padding: 0.5, pane: 'onlineTrails' });
  }
  // One line for each color, however many aircraft share it.
  const byColor = new Map();
  looks.forEach(({ trail }, i) => {
    if (!byColor.has(painted[i])) byColor.set(painted[i], []);
    byColor.get(painted[i]).push(...onlineRuns(trail)
      .map((run) => run.points.map((p) => [p.lat, p.lon])));
  });
  const line = (latlngs, color, weight, opacity) => L.polyline(latlngs, {
    color, weight, opacity, renderer: onlineRenderer, interactive: false,
  });
  // A thin white casing lifts the color off the busy light map.
  onlineTrail = L.layerGroup([
    line([...byColor.values()].flat(), '#ffffff', 3, darkQuery.matches ? 0.2 : 0.6),
    ...Array.from(byColor, ([color, latlngs]) => line(latlngs, color, 1.5, 0.8)),
  ]).addTo(map);
}

// The online credit that the map shows.
let credited = '';

function applyCredit() {
  const wanted = props.credit ? creditHtml(props.source) : '';
  if (wanted === credited) return;
  if (credited) map.attributionControl.removeAttribution(credited);
  if (wanted) map.attributionControl.addAttribution(wanted);
  credited = wanted;
}

function placeEndLabels() {
  const { x: width } = map.getSize();
  for (const { position, element } of endLabels) {
    const size = { width: element.offsetWidth, height: element.offsetHeight };
    element.classList.toggle('flip',
      flipsLeft(map.latLngToContainerPoint(position), size, width, 9));
  }
}

function removePair({ lines, label }) {
  for (const layer of [...lines, label]) layer.remove();
}

// A line between the two aircraft of each close pair, and their gap.
function renderPairs() {
  const present = new Set();
  for (const pair of props.pairs) {
    const ends = [markers.get(pair.a.hex), markers.get(pair.b.hex)];
    if (!ends[0] || !ends[1]) continue;
    present.add(pair.key);
    if (!pairLayers.has(pair.key)) {
      const line = (color, weight) => L.polyline([], {
        color, weight, opacity: 1, interactive: false, pane: 'pairs',
      }).addTo(map);
      const text = document.createElement('span');
      text.className = 'near-label';
      const label = L.marker([0, 0], {
        icon: L.divIcon({ html: text, className: 'label-anchor', iconSize: [0, 0] }),
        pane: 'labels', interactive: false, keyboard: false,
      }).addTo(map);
      pairLayers.set(pair.key, { lines: [line('#2a1200', 5), line(PROXIMITY_COLOR, 2.5)], label, text });
    }
    const layer = pairLayers.get(pair.key);
    layer.ends = ends;
    for (const line of layer.lines) line.setLatLngs(ends.map(({ marker }) => marker.getLatLng()));
    layer.text.textContent = gapText(pair);
  }
  for (const [key, layer] of pairLayers) {
    if (!present.has(key)) {
      removePair(layer);
      pairLayers.delete(key);
    }
  }
}

// How far from its aircraft an own label starts: clear of the symbol and its rings.
function clearOf({ emergency, body }, hex) {
  let share = 1;
  // As the rings in style.css: emergency, near, selected.
  if (emergency) share = 1.35 * RING_SHARE;
  else if (body.classList.contains('near')) share = RING_SHARE + 0.45;
  else if (hex === props.selected) share = RING_SHARE;
  return half * share + 4;
}

// The symbols take their size from that of the map; style.css draws them from it.
function fitSymbols() {
  const { x, y } = map.getSize();
  half = flatAircraftPx(x, y, props.phone);
  // The path is 25 units long in a box of 26.
  map.getContainer().style.setProperty('--plane', `${((2 * half * 26) / 25).toFixed(2)}px`);
}

// The gap labels, which other labels then keep clear of.
function placeGaps() {
  return props.pairs.flatMap(({ key }) => {
    const layer = pairLayers.get(key);
    if (!layer) return [];
    const [a, b] = layer.ends.map(({ marker }) => map.latLngToContainerPoint(marker.getLatLng()));
    const at = gapAnchor(a, b);
    const width = layer.text.offsetWidth;
    at.x = keepWithin(at.x, width, map.getSize().x);
    layer.label.setLatLng(map.containerPointToLatLng(at));
    return [{
      hex: key, x: at.x - width / 2, y: at.y, width, height: layer.text.offsetHeight,
    }];
  });
}

function writeLabel(text, anchor, box) {
  text.style.transform = `translate(${box.x - anchor.x}px, ${box.y - anchor.y}px)`;
}

// Thins and flips the labels for the view as it is now.
function placeLabels() {
  placeEndLabels();
  const { x: width, y: height } = map.getSize();
  const boxes = [];
  const others = [];
  const { receiver } = props.view;
  // Read once, before any label is written.
  const controls = controlRects(container.value);
  const taken = [...controls];
  for (const [hex, entry] of markers) {
    const { marker, text } = entry;
    // Measured once per text, and again if the map had no size then.
    if (!entry.size.width) entry.size = { width: text.offsetWidth, height: text.offsetHeight };
    const anchor = map.latLngToContainerPoint(marker.getLatLng());
    entry.shown = false;
    taken.push(symbolBox(anchor, half));
    if (anchor.x >= 0 && anchor.x <= width && anchor.y >= 0 && anchor.y <= height) {
      const selected = hex === props.selected;
      const forced = selected || Boolean(entry.emergency);
      const box = placeLabel(anchor, entry.size, width, clearOf(entry, hex));
      // Leaflet stacks markers by screen height, plus the offset.
      const order = anchor.y + marker.options.zIndexOffset;
      if (forced) {
        writeLabel(text, anchor, box);
        boxes.push({
          hex, forced, order, ...box,
        });
      } else {
        others.push({
          hex, anchor, size: entry.size, clear: clearOf(entry, hex), home: box, order, text,
        });
      }
    }
  }
  const chosen = onlineMarkers.get(props.selected);
  if (chosen?.tag) {
    const anchor = map.latLngToContainerPoint(chosen.marker.getLatLng());
    const box = placeLabel(anchor,
      { width: chosen.label.offsetWidth, height: chosen.label.offsetHeight }, width, half * RING_SHARE + 4);
    chosen.label.style.transform = `translate(${box.x - anchor.x}px, ${box.y - anchor.y}px)`;
    chosen.label.style.visibility = 'inherit';
    boxes.push({
      hex: props.selected, forced: true, order: Number.MAX_SAFE_INTEGER, ...box,
    });
  }
  for (const { marker } of onlineMarkers.values()) {
    taken.push(symbolBox(map.latLngToContainerPoint(marker.getLatLng()), half));
  }
  if (receiver) taken.push(symbolBox(map.latLngToContainerPoint([receiver.lat, receiver.lon]), 9));
  // Forced and gap labels first, then the own ones in the room they leave.
  boxes.sort((a, b) => a.order - b.order);
  const first = [...placeGaps(), ...boxes];
  const shown = thinLabels(first);
  others.sort((a, b) => a.order - b.order);
  const fitted = fitOwnLabels(others, {
    width,
    height: height - props.inset,
    taken,
    fixed: first.filter((box) => shown.has(box.hex)),
  }, ownMemory, performance.now());
  ownMemory = fitted.memory;
  for (const {
    hex, anchor, home, order, text,
  } of others) {
    const box = fitted.boxes.get(hex);
    // A hidden one waits at home, for the pointer.
    writeLabel(text, anchor, box ?? home);
    if (!box) continue;
    shown.add(hex);
    boxes.push({ hex, order, ...box });
  }
  boxes.sort((a, b) => a.order - b.order);
  labelBoxes = boxes.filter((box) => shown.has(box.hex));
  for (const [key, { text }] of pairLayers) text.style.visibility = shown.has(key) ? '' : 'hidden';
  for (const [hex, entry] of markers) {
    entry.shown = shown.has(hex);
    showLabel(entry);
  }
  placeOnlineLabels(controls);
}

// In the room the own labels and all aircraft leave, nearest to the receiver first.
function placeOnlineLabels(controls) {
  if (!onlineMarkers.size) {
    onlineBoxes = [];
    return;
  }
  const { x: width, y: height } = map.getSize();
  const { receiver } = props.view;
  const taken = [...labelBoxes, ...controls];
  const at = (marker) => map.latLngToContainerPoint(marker.getLatLng());
  for (const { marker } of markers.values()) taken.push(symbolBox(at(marker), half));
  if (receiver) taken.push(symbolBox(map.latLngToContainerPoint([receiver.lat, receiver.lon]), 9));
  const items = [];
  for (const item of props.online) {
    const entry = onlineMarkers.get(item.hex);
    if (!entry) continue;
    const anchor = at(entry.marker);
    if (anchor.x < 0 || anchor.x > width || anchor.y < 0 || anchor.y > height) continue;
    taken.push(symbolBox(anchor, half));
    if (item.hex === props.selected) continue;
    items.push({
      hex: item.hex,
      anchor,
      size: sizeOfLabel(labelText(item)),
      clear: half + 3,
      rank: item.emergency ? -1
        : (receiver ? map.distance([receiver.lat, receiver.lon], [item.lat, item.lon]) : 0),
    });
  }
  const fitted = fitLabels(items, { width, height: height - props.inset, taken },
    onlineMemory, performance.now());
  onlineMemory = fitted.memory;
  onlineBoxes = Array.from(fitted.boxes, ([hex, box]) => ({ hex, ...box }));
  const anchors = new Map(items.map((item) => [item.hex, item.anchor]));
  for (const [hex, { text }] of onlineMarkers) {
    const box = fitted.boxes.get(hex);
    // The icon is 32 px with the aircraft in its middle.
    const transform = box
      ? `translate(${Math.round(box.x - anchors.get(hex).x + 16)}px, ${Math.round(box.y - anchors.get(hex).y + 16)}px)`
      : '';
    text.classList.toggle('placed', Boolean(box));
    if (text.style.transform !== transform) text.style.transform = transform;
  }
}

function renderMarkers() {
  const present = new Set();
  for (const item of props.view.aircraft.filter(hasPosition)) {
    present.add(item.hex);
    if (!markers.has(item.hex)) markers.set(item.hex, createMarker(item));
    const entry = markers.get(item.hex);
    const {
      marker, tag, body, svg, text,
    } = entry;
    const selected = item.hex === props.selected;
    const heading = headingOf(item);
    const order = (item.emergency ? 2000 : 0) + (selected ? 1000 : 0);
    for (const layer of [marker, tag]) {
      layer.setLatLng([item.lat, item.lon]);
      layer.setZIndexOffset(order);
    }
    entry.emergency = item.emergency;
    // The emergency mark wins over the proximity ring.
    body.classList.toggle('near', !item.emergency
      && props.pairs.some(({ a, b }) => a.hex === item.hex || b.hex === item.hex));
    svg.firstChild.setAttribute('d', heading === undefined ? DOT_PATH : PLANE_PATH);
    svg.style.transform = heading === undefined ? '' : `rotate(${heading}deg)`;
    body.style.setProperty('--c', colorOf(props.view.colors, item));
    body.classList.toggle('emergency', Boolean(item.emergency));
    body.classList.toggle('selected', selected);
    const words = labelText(item);
    if (text.textContent !== words) {
      // Leaflet takes strings as HTML, so the text goes into the element.
      text.textContent = words;
      entry.size = { width: 0, height: 0 };
    }
    text.classList.toggle('selected', selected);
    text.classList.toggle('emergency', Boolean(item.emergency));
  }
  for (const [hex, entry] of markers) {
    if (!present.has(hex)) {
      removeMarker(entry);
      markers.delete(hex);
    }
  }
}

// A white casing sets the trails off from a dark ground.
function drawTrail(group, points, color) {
  group.clearLayers();
  // The parts received, smoothed with the others.
  const latlngs = ownRuns(points).map((run) => run.points.map((p) => [p.lat, p.lon]));
  const line = (stroke, weight, opacity) => L.polyline(latlngs, {
    color: stroke, weight, opacity, renderer, interactive: false,
  }).addTo(group);
  if (darkQuery.matches) line('#ffffff', 5.5, 0.55);
  line(color, 3.5, darkQuery.matches ? 1 : 0.8);
}

function renderTrails() {
  const { aircraft, colors } = props.view;
  const trails = ownLook(props.view.trails, aircraft, props.online);
  for (const [hex, { points, item }] of trails) {
    if (!trailLayers.has(hex)) trailLayers.set(hex, { group: L.layerGroup().addTo(map), key: '' });
    const layer = trailLayers.get(hex);
    const color = colorOf(colors, item);
    const key = [points.length, points[0]?.t, points[points.length - 1]?.t, color,
      darkQuery.matches, points.filter((point) => point.online).length].join();
    if (layer.key === key) continue;
    layer.key = key;
    drawTrail(layer.group, points, color);
  }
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
      radius: meters, fill: false, weight: 1.5, opacity: 0.85, className: 'range-ring',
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
    radius: 7, color: '#ffffff', weight: 3, fillOpacity: 1, className: 'receiver-mark',
    interactive: false,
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

// Remembers the live framing before the first past flight moves the map. The view and the
// flight change together, so either of their watchers can get here first.
function keepLiveFraming() {
  liveFraming ??= { center: map.getCenter(), zoom: map.getZoom(), userMoved: userMoved.value };
}

// Room for the end labels beside the track, and for the controls below it.
function frameFlight() {
  const { points } = props.flight;
  if (!points.length) return;
  const size = map.getSize();
  const key = `flight,${props.flight.id},${props.covered},${size.x},${size.y}`;
  if (key === fitKey || !size.x || !size.y) return;
  fitKey = key;
  keepLiveFraming();
  const bounds = L.latLngBounds(smoothPath(points).map((p) => [p.lat, p.lon]));
  move(() => map.fitBounds(bounds, {
    paddingTopLeft: [36, 36],
    paddingBottomRight: [110, props.covered + 90],
    maxZoom: points.length > 1 ? 13 : 10,
    animate: false,
  }));
}

function endMarkers({ kind, text, point }, color) {
  const position = [point.lat, point.lon];
  const element = document.createElement('span');
  element.className = `plane-label past-label ${kind}`;
  element.textContent = text;
  endLabels.push({ position, element });
  return [
    L.circleMarker(position, {
      radius: 6, weight: 3, color: kind === 'start' ? color : '#ffffff',
      fillColor: kind === 'start' ? '#ffffff' : color, fillOpacity: 1, interactive: false,
    }),
    L.marker(position, {
      icon: L.divIcon({ html: element, className: 'label-anchor', iconSize: [0, 0] }),
      pane: 'labels', interactive: false, keyboard: false,
    }),
  ];
}

function renderFlight() {
  flightLayer.clearLayers();
  endLabels = [];
  if (!props.flight) return;
  const { points, color, ends } = props.flight;
  if (!points.length) return;
  const trail = L.layerGroup().addTo(flightLayer);
  if (points.length > 1) drawTrail(trail, points, color);
  for (const end of ends) {
    for (const layer of endMarkers(end, color)) layer.addTo(flightLayer);
  }
  placeEndLabels();
}

function changeFlight(flight, previous) {
  unsaved = false;
  if (flight && !previous) keepLiveFraming();
  if (flight?.id !== previous?.id) userMoved.value = false;
  renderFlight();
  if (!flight && liveFraming) {
    userMoved.value = liveFraming.userMoved;
    const { center, zoom } = liveFraming;
    move(() => map.setView(center, zoom, { animate: false }));
    liveFraming = undefined;
    fitKey = '';
  }
  centerMap();
}

// Never moves the map after the user has panned or zoomed it.
function centerMap() {
  if (userMoved.value) return;
  if (props.flight) {
    frameFlight();
    return;
  }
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
  renderOnline();
  renderOnlineTrails();
  renderPairs();
  centerMap();
  placeLabels();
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

// The ground has changed between light and dark.
function redrawGrid() {
  grid.redraw();
  renderFlight();
  renderOnlineTrails();
}

// Back to the initial view, with auto zoom on again.
function reset() {
  // On a past flight this is about its framing; the saved live view stays.
  if (!props.flight) {
    forgetView('2d');
    unsaved = false;
  }
  userMoved.value = false;
  fitKey = '';
  centeredOnReceiver = false;
  fittedToAircraft = false;
  centerMap();
}

// The scale of the map, for the replay to tell whether anything moved.
function pixelsPerNm() {
  const { lat } = map.getCenter();
  return (1852 * 256 * 2 ** map.getZoom()) / (40075016.7 * Math.cos((lat * Math.PI) / 180));
}

// Shows two aircraft together; counts as the user's move, so Reset view goes back.
function frame(hexes) {
  const points = hexes.flatMap((hex) => markers.get(hex)?.marker.getLatLng() ?? []);
  if (points.length < 2) return;
  userMove();
  move(() => map.fitBounds(L.latLngBounds(points), {
    paddingTopLeft: [60, 90],
    paddingBottomRight: [90, props.inset + 90],
    maxZoom: 12,
    animate: false,
  }));
}

const touched = () => { if (!moving) userMove(); };
// Arrow keys pan without a drag; zoom keys are caught by zoomstart.
const pressed = (event) => { if (event.key.startsWith('Arrow')) userMove(); };
const applyInset = () => container.value.style.setProperty('--inset', `${props.inset}px`);

onMounted(() => {
  map = L.map(container.value, { zoomControl: false, zoomSnap: 0.25, maxZoom: 19 });
  // Set before any tiles, so that no other view is shown or loaded first.
  const saved = loadView('2d');
  if (saved) map.setView([saved.lat, saved.lon], saved.zoom, { animate: false });
  else map.setView([0, 0], 2);
  userMoved.value = Boolean(saved);
  // Leaves room for the OpenStreetMap credit on one line.
  map.attributionControl.setPrefix(false);
  // Its own pane, so that the dark mode filter on street tiles leaves the grid alone.
  map.createPane('grid').style.zIndex = 200;
  map.createPane('labels').style.zIndex = 620;
  // Above the trails, below the aircraft.
  map.createPane('pairs').style.zIndex = 450;
  streets = L.tileLayer('https://tile.openstreetmap.org/{z}/{x}/{y}.png', {
    maxZoom: 19,
    attribution: '&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors',
  });
  grid = createGrid();
  applyGround();
  darkQuery.addEventListener('change', redrawGrid);
  renderer = L.canvas({ padding: 0.5 });
  rings = L.layerGroup().addTo(map);
  flightLayer = L.layerGroup().addTo(map);
  map.on('dragstart zoomstart', touched);
  map.on('moveend', remember);
  stopLeaving = onLeave(remember);
  map.on('zoomend', showRingLabels);
  // Before the labels are placed around the new size.
  map.on('resize', fitSymbols);
  map.on('moveend zoomend resize', placeLabels);
  container.value.addEventListener('keydown', pressed);
  observer = new ResizeObserver(() => {
    map.invalidateSize();
    centerMap();
  });
  observer.observe(container.value);
  applyInset();
  fitSymbols();
  render();
  applyCredit();
  if (props.flight) changeFlight(props.flight);
});
onBeforeUnmount(() => {
  remember();
  stopLeaving();
  darkQuery.removeEventListener('change', redrawGrid);
  observer.disconnect();
  markers.forEach(removeMarker);
  markers.clear();
  onlineMarkers.clear();
  pairLayers.clear();
  map.remove();
});
// New online data redraws only its own markers.
function redrawOnline() {
  renderOnline();
  // Some of them have an own part behind them.
  renderTrails();
  renderOnlineTrails();
  placeLabels();
}
// Behind another view the map is left as it is, and drawn up to date when shown again.
watch(() => [props.view, props.selected, props.pairs], () => { if (props.active) render(); });
watch(() => props.online, () => { if (props.active) redrawOnline(); });
watch(() => props.active, (active) => {
  if (!active) return;
  render();
  redrawOnline();
});
watch(() => [props.credit, props.source], applyCredit);
// A lookup has named an aircraft.
watch(() => knownRegistrations.size, () => {
  for (const entry of onlineMarkers.values()) entry.item = undefined;
  if (!props.active) return;
  render();
  redrawOnline();
});
watch(() => props.phone, () => {
  fitSymbols();
  placeLabels();
});
watch(() => [props.farthestNm, props.covered], centerMap);
watch(() => props.inset, applyInset);
watch(() => props.tiles, applyGround);
watch(() => props.flight, changeFlight);

defineExpose({ reset, frame, pixelsPerNm });
</script>

<template>
  <div ref="container" class="map"></div>
</template>
