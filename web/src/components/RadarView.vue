<script setup>
import {
  computed, onBeforeUnmount, onMounted, reactive, ref, watch,
} from 'vue';
import { useAirspace } from '../composables/useAirspace.js';
import { useWeather } from '../composables/useWeather.js';
import { thinLabels } from '../labels.js';
import { hasPosition } from '../lib.js';
import { sourceOf } from '../online.js';
import { emptyMap, prepareMap } from '../radar/airspace.js';
import {
  COLORS, drawFlight, drawGap, drawMap, drawPairLine, drawTraffic, FONT, gapBox, tagFont,
} from '../radar/draw.js';
import {
  directionOffset, historyDots, mapAgeDays, passesFilter, STALE_MAP_DAYS,
} from '../radar/features.js';
import {
  DOUBLE_FACTOR, keyFactor, PAN_KEYS, PAN_PX, wheelFactor,
} from '../radar/input.js';
import { fitBlocks, placeBlocks } from '../radar/placement.js';
import {
  panBy, projection, RANGE, screenOf, viewAround, zoomAt,
} from '../radar/projection.js';
import {
  alternatePhase, emergencyCode, isDimmed, tagColumns, tagLines, targetSymbol,
} from '../radar/tags.js';
import { statusLines } from '../radar/status.js';
import { gapAnchor, gapText, keepWithin } from '../proximity.js';
import { pickNearest } from '../map3d/math.js';
import { EMERGENCY_COLOR } from '../colors.js';
import { smoothPath } from '../smooth.js';
import {
  forgetView, loadView, onLeave, saveView,
} from '../prefs.js';
import { knownRegistrations, knownTypes } from '../types.js';
import RadarLegend from './RadarLegend.vue';
import '../styles/radar.css';

const props = defineProps({
  view: { type: Object, required: true },
  selected: { type: String, default: undefined },
  // Height at the bottom that framing keeps clear, and what covers the bottom now.
  covered: { type: Number, default: 0 },
  inset: { type: Number, default: 0 },
  flight: { type: Object, default: undefined },
  layers: { type: Object, required: true },
  filter: { type: Object, required: true },
  line: { type: Number, required: true },
  range: { type: Number, required: true },
  phone: { type: Boolean, default: false },
  pairs: { type: Array, required: true },
  shownRange: { type: Number, default: 0 },
  // Dim targets, with a data block only when selected.
  online: { type: Array, default: () => [] },
  credit: { type: Boolean, default: false },
  // The online service, whose name is given.
  source: { type: Object, default: () => sourceOf() },
  // Whether online aircraft can be switched on, for the legend.
  onlineAvailable: { type: Boolean, default: false },
});
// update:range is the live range, to remember; shown is what is on screen now.
const emit = defineEmits(['select', 'update:range', 'shown', 'signed-out', 'moved']);

// Room kept at the bottom of the scope: just above the note line, as only two buttons lie
// over that corner.
const CONTROLS_PX = 22;
const PICK_PX = 24;
// Emergencies and CA go between bright and dim this often.
const BLINK_MS = 1000;
// A wheel turn is over when it has been still this long.
const WHEEL_END_MS = 300;

const root = ref();
const mapCanvas = ref();
const trafficCanvas = ref();
const probe = ref();
const legend = ref();
const size = reactive({ width: 0, height: 0 });
const { data, error } = useAirspace(() => emit('signed-out'));
const blinkQuery = window.matchMedia('(prefers-reduced-motion: reduce)');
const { weather } = useWeather(() => emit('signed-out'));
// The time on the scope, moved on once a second; the canvases are not redrawn for it.
const clockNow = ref(Math.floor(Date.now() / 1000) * 1000);
const block = computed(() => statusLines({
  replay: Boolean(props.view.replay),
  now: clockNow.value,
  weather: weather.value,
  range: props.shownRange || props.range,
  filter: props.filter,
  past: Boolean(props.flight),
}));

// The live view and, while a past flight is shown, its own; panning one leaves the other.
const saved = loadView('radar');
let live = saved || { e: 0, n: 0, range: props.range };
// Whether the user's latest movement still has to be saved.
let unsaved = false;
let wheelEnd;
let stopLeaving;
let past;
let pastPanned = false;
let movedNow;
let safe = { top: 0, left: 0, right: 0 };
let places = new Map();
let picks = [];
let onlinePicks = [];
let onlinePlaces = new Map();
let prepared = emptyMap();
let preparedFor = '';
let frame = 0;
let mapDirty = true;
// Whether targets or blocks have to be placed again, and the last placement.
let placeDirty = true;
let placement;
let timer;
let observer;
let clock = {};
// Names and compass numbers of the map as last drawn.
let labels = [];
let shown;

const receiver = computed(() => props.view.receiver);
const age = computed(() => mapAgeDays(data.value?.fetched_at, Date.now()));
const hasMap = computed(() => Boolean(data.value?.available));
const center = () => receiver.value || { lat: 0, lon: 0 };

const current = () => (props.flight ? past || live : live);
function setView(next) {
  if (props.flight) {
    past = next;
    pastPanned = true;
  }
  else {
    live = next;
    if (!props.view.replay) unsaved = true;
    if (next.range !== props.range) emit('update:range', next.range);
  }
}

// Only the user's own view of the live scope is remembered.
function remember() {
  clearTimeout(wheelEnd);
  if (!unsaved) return;
  unsaved = false;
  saveView('radar', live);
}

function rect() {
  return {
    left: safe.left + 2,
    top: 2,
    right: size.width - safe.right - 2,
    bottom: Math.max(120, size.height - props.covered - CONTROLS_PX),
  };
}

function prepare() {
  const { lat, lon } = center();
  const key = [lat, lon, data.value?.fetched_at, data.value?.available].join();
  if (key === preparedFor) return;
  preparedFor = key;
  prepared = prepareMap(data.value, projection(center()));
  mapDirty = true;
}

function fit(canvas) {
  const ratio = window.devicePixelRatio || 1;
  const [w, h] = [Math.round(size.width * ratio), Math.round(size.height * ratio)];
  if (canvas.width !== w || canvas.height !== h) {
    canvas.width = w;
    canvas.height = h;
    mapDirty = true;
  }
  const context = canvas.getContext('2d');
  context.setTransform(ratio, 0, 0, ratio, 0, 0);
  return context;
}

function flightShapes(screen, project) {
  const { points, ends, color } = props.flight;
  const at = (p) => screen.at(project(p.lat, p.lon));
  return {
    path: smoothPath(points).map(at),
    ends: ends.map((end) => ({ ...end, ...at(end.point) })),
    // The radar's own colors: red stays the emergency.
    color: color === EMERGENCY_COLOR ? COLORS.emergency : COLORS.selected,
  };
}

// Where the controls lie over the scope, for the data blocks to avoid.
function controlBoxes(selector = '.near-notice, '
  + '.phone-buttons, .recenter, .radar-status p, .radar-note.stacked') {
  const origin = root.value.getBoundingClientRect();
  return [...root.value.parentElement.querySelectorAll(selector)]
    .map((element) => {
      const box = element.getBoundingClientRect();
      return {
        x: box.left - origin.left, y: box.top - origin.top, width: box.width, height: box.height,
      };
    });
}

// 1 while what blinks is dim; reduced motion keeps it bright.
const blinkStep = (now) => (blinkQuery.matches ? 0 : Math.floor(now / BLINK_MS) % 2);

// The alternating field: the placed blocks keep their size, only their text changes.
function retag(phase) {
  for (const target of [...placement.targets, ...placement.online]) {
    target.lines = tagLines(target.item, { ...target.options, phase });
  }
}

// The blink only repaints: placing the blocks is the costly part.
function paintTraffic(context) {
  const soft = !props.view.replay && blinkStep(Date.now()) ? 0.75 : 1;
  const {
    targets, online, blocks, gaps, fontSize, lineHeight, flight,
  } = placement;
  for (const target of [...targets, ...online]) {
    target.soft = soft;
    target.blink = target.emergency ? soft : 1;
  }
  drawTraffic(context, {
    ...size, targets, online, blocks, labels, fontSize, lineHeight,
  });
  for (const gap of gaps) drawPairLine(context, ...gap.ends);
  for (const gap of gaps.filter((g) => g.written)) drawGap(context, gap.text, gap.box);
  if (flight) drawFlight(context, { ...flight, fontSize, width: size.width });
}

function place(context, screen, project) {
  const now = Date.now();
  const phase = alternatePhase(now);
  const fontSize = props.phone ? 12.5 : 12;
  const lineHeight = fontSize + 2;
  // Own tags are bold, which some fonts write wider.
  const [plainChar, boldChar] = [false, true].map((bold) => {
    context.font = tagFont(fontSize, bold);
    return context.measureText('0').width;
  });
  const targets = [];
  const dotsOf = (trail) => historyDots(trail).map((p) => screen.at(project(p.lat, p.lon)));
  const paired = new Set(props.pairs.flatMap(({ a, b }) => [a.hex, b.hex]));
  for (const item of props.view.aircraft) {
    const near = paired.has(item.hex);
    // Both of a close pair show, whatever the altitude filter says.
    if (!hasPosition(item) || !(near || passesFilter(item, props.filter, props.selected))) continue;
    const position = project(item.lat, item.lon);
    const at = screen.at(position);
    if (at.x < -40 || at.y < -40 || at.x > size.width + 40 || at.y > size.height + 40) continue;
    const selected = item.hex === props.selected;
    const emergency = Boolean(emergencyCode(item));
    const options = {
      selected, type: knownTypes.get(item.hex), phase, near, own: true,
    };
    const lines = tagLines(item, options);
    const offset = directionOffset(item, props.line);
    let color = selected ? COLORS.selected : COLORS.tag;
    if (emergency) color = COLORS.emergency;
    targets.push({
      hex: item.hex,
      ...at,
      color,
      emergency,
      dim: isDimmed(item),
      symbol: targetSymbol(item, selected),
      lines,
      item,
      options,
      forced: selected || emergency || near,
      near,
      width: Math.ceil(tagColumns(item, options) * boldChar) + 2,
      height: lines.length * lineHeight,
      bold: true,
      dots: dotsOf(props.view.trails.get(item.hex)),
      ahead: offset && screen.at([position[0] + offset[0], position[1] + offset[1]]),
    });
  }
  // Online ones are full targets in the same colors, only drawn thinner. Selected and
  // emergency ones are placed with the own, the others afterwards in the room that is left.
  const online = [];
  for (const item of props.online) {
    if (!passesFilter(item, props.filter, props.selected)) continue;
    const position = project(item.lat, item.lon);
    const at = screen.at(position);
    if (at.x < -40 || at.y < -40 || at.x > size.width + 40 || at.y > size.height + 40) continue;
    const selected = item.hex === props.selected;
    const emergency = Boolean(emergencyCode(item));
    // OpenSky sends no type; a lookup of this aircraft may have found it.
    const options = { selected, type: item.type || knownTypes.get(item.hex), phase };
    const lines = tagLines(item, options);
    const offset = directionOffset(item, props.line);
    let color = selected ? COLORS.selected : COLORS.tag;
    if (emergency) color = COLORS.emergency;
    (selected || emergency ? targets : online).push({
      hex: item.hex,
      ...at,
      color,
      emergency,
      // Never dimmed: a position from the service is always some seconds old.
      dim: false,
      symbol: targetSymbol(item, selected),
      lines,
      item,
      options,
      forced: selected || emergency,
      width: Math.ceil(tagColumns(item, options) * plainChar) + 2,
      height: lines.length * lineHeight,
      dots: dotsOf(item.trail),
      ahead: offset && screen.at([position[0] + offset[0], position[1] + offset[1]]),
    });
  }
  const area = rect();
  const byHex = new Map(targets.map((t) => [t.hex, t]));
  const gaps = props.pairs.flatMap((pair) => {
    const ends = [byHex.get(pair.a.hex), byHex.get(pair.b.hex)];
    if (!ends[0] || !ends[1]) return [];
    const text = gapText(pair);
    const box = gapBox(context, text, gapAnchor(...ends));
    box.x = keepWithin(box.x + box.width / 2, box.width, size.width) - box.width / 2;
    return [{
      ends, text, hex: pair.key, box,
    }];
  });
  // Of gap labels that would cover each other, the closest pair keeps its own.
  const clear = thinLabels(gaps.map(({ hex, box }) => ({ hex, ...box })));
  for (const gap of gaps) gap.written = clear.has(gap.hex);
  // Blocks of targets off the scope would only be dragged to its edge.
  const inside = targets.filter((t) => t.x >= area.left && t.x <= area.right
    && t.y >= area.top && t.y <= size.height - props.inset);
  const room = {
    ...area, bottom: Math.max(area.bottom, size.height - props.inset - 4), obstacles: [...controlBoxes(), ...gaps.filter((gap) => gap.written).map((gap) => gap.box)],
  };
  const leader = props.phone ? 22 : 26;
  const placed = placeBlocks(inside, { ...room, symbols: targets }, places, leader);
  places = placed.places;
  const rest = fitBlocks(online.filter((t) => t.x >= area.left && t.x <= area.right
    && t.y >= area.top && t.y <= size.height - props.inset), {
    ...room, symbols: [...targets, ...online], taken: [...placed.blocks.values()],
  }, onlinePlaces, leader);
  onlinePlaces = rest.places;
  const blocks = new Map([...placed.blocks, ...rest.blocks]);
  const pickable = (t) => ({
    hex: t.hex, x: t.x, y: t.y, box: blocks.get(t.hex)?.box,
  });
  picks = targets.map(pickable);
  onlinePicks = online.map(pickable);
  placement = {
    targets,
    online,
    blocks,
    gaps,
    fontSize,
    lineHeight,
    flight: props.flight && flightShapes(screen, project),
  };
}

function paint() {
  frame = 0;
  if (!size.width || !size.height) return;
  prepare();
  const map = fit(mapCanvas.value);
  const over = fit(trafficCanvas.value);
  const screen = screenOf(current(), rect());
  if (shown !== current().range) {
    shown = current().range;
    emit('shown', shown);
  }
  const away = props.flight ? pastPanned
    : Boolean(live.e || live.n) || Math.abs(live.range - RANGE.initial) > 0.5;
  if (away !== movedNow) {
    movedNow = away;
    emit('moved', away);
  }
  const mapRedrawn = mapDirty;
  if (mapDirty) {
    mapDirty = false;
    const started = performance.now();
    labels = drawMap(map, {
      ...size,
      rect: rect(),
      screen,
      view: current(),
      data: prepared,
      layers: props.layers,
      receiver: receiver.value,
      magVar: data.value?.mag_var,
      // Compass numbers and names under these are left out.
      covered: controlBoxes('.phone-buttons, .radar-note.stacked, .radar-block'),
    });
    // For checking that traffic updates leave the map alone.
    root.value.dataset.mapDraws = Number(root.value.dataset.mapDraws || 0) + 1;
    root.value.dataset.mapMs = (performance.now() - started).toFixed(1);
  }
  const started = performance.now();
  if (placeDirty || mapRedrawn || !placement) {
    placeDirty = false;
    place(over, screen, projection(center()));
    // For checking that the blink and the field swap leave the blocks alone.
    root.value.dataset.places = Number(root.value.dataset.places || 0) + 1;
  }
  paintTraffic(over);
  root.value.dataset.trafficMs = (performance.now() - started).toFixed(1);
}

function schedule() {
  frame ||= requestAnimationFrame(paint);
}

function redraw(map = false) {
  mapDirty ||= map;
  placeDirty = true;
  schedule();
}

// Frames a past flight; without a track the view stays.
function frameFlight() {
  if (!props.flight?.points.length) return;
  const project = projection(center());
  past = viewAround(props.flight.points.map((p) => project(p.lat, p.lon)));
  pastPanned = false;
  redraw(true);
}

// Shows two aircraft together; counts as the user's move.
function frameAircraft(hexes) {
  const project = projection(center());
  const points = props.view.aircraft.filter((a) => hexes.includes(a.hex) && hasPosition(a))
    .map((a) => project(a.lat, a.lon));
  if (points.length < 2) return;
  setView(viewAround(points));
  remember();
  places = new Map();
  onlinePlaces = new Map();
  redraw(true);
}

function reset() {
  if (props.flight) frameFlight();
  else {
    forgetView('radar');
    unsaved = false;
    live = { e: 0, n: 0, range: RANGE.initial };
    emit('update:range', RANGE.initial);
    redraw(true);
  }
}

function zoom(factor) {
  const area = rect();
  const middle = { x: (area.left + area.right) / 2, y: (area.top + area.bottom) / 2 };
  setView(zoomAt(current(), area, middle, factor));
  remember();
  redraw(true);
}

// Gestures: one finger or the mouse pans, two pinch; a press that does not move selects.
const pointers = new Map();
let moved = 0;
let pointerType;

const local = (event) => {
  const box = root.value.getBoundingClientRect();
  return { x: event.clientX - box.left, y: event.clientY - box.top };
};
const spread = () => {
  const [a, b] = [...pointers.values()];
  return {
    x: (a.x + b.x) / 2, y: (a.y + b.y) / 2, distance: Math.hypot(a.x - b.x, a.y - b.y),
  };
};

function down(event) {
  if (event.button > 0) return;
  pointerType = event.pointerType;
  try {
    trafficCanvas.value.setPointerCapture(event.pointerId);
  } catch (err) {
    console.warn('pointer capture failed:', err);
  }
  if (!pointers.size) moved = 0;
  pointers.set(event.pointerId, local(event));
}

function move(event) {
  const last = pointers.get(event.pointerId);
  if (!last) return;
  const at = local(event);
  const before = pointers.size === 2 ? spread() : undefined;
  pointers.set(event.pointerId, at);
  moved += Math.hypot(at.x - last.x, at.y - last.y);
  if (before) {
    const after = spread();
    moved += 10;
    let next = panBy(current(), rect(), after.x - before.x, after.y - before.y);
    if (before.distance > 0) next = zoomAt(next, rect(), after, after.distance / before.distance);
    setView(next);
    redraw(true);
  } else if (pointers.size === 1 && moved > 6) {
    setView(panBy(current(), rect(), at.x - last.x, at.y - last.y));
    redraw(true);
  }
}

function pick(at) {
  const inBox = (slop) => ({ box }) => box && at.x >= box.x - slop && at.x <= box.x + box.width + slop
    && at.y >= box.y - slop && at.y <= box.y + box.height + slop;
  // An own aircraft wins over an online one, except right on the latter's block.
  return (picks.findLast(inBox(6)) ?? onlinePicks.findLast(inBox(0)))?.hex
    ?? pickNearest(picks, at, PICK_PX)
    ?? onlinePicks.findLast(inBox(6))?.hex ?? pickNearest(onlinePicks, at, PICK_PX);
}

function up(event) {
  if (!pointers.has(event.pointerId)) return;
  pointers.delete(event.pointerId);
  if (!pointers.size) remember();
  if (event.type === 'pointerup' && !pointers.size && moved <= 6) {
    const hex = pick(local(event));
    if (hex) emit('select', hex);
  }
}

// Zooms about a point; a run of these is saved when it has ended.
function zoomOn(point, factor) {
  setView(zoomAt(current(), rect(), point, factor));
  clearTimeout(wheelEnd);
  wheelEnd = setTimeout(remember, WHEEL_END_MS);
  redraw(true);
}

function wheel(event) {
  zoomOn(local(event), wheelFactor(event));
}

// A mouse only: two quick taps on a phone are two selections.
function doubled(event) {
  if (pointerType === 'mouse') zoomOn(local(event), DOUBLE_FACTOR);
}

// The keys of the maps: + and - zoom, the arrows move.
function pressed(event) {
  if (event.altKey || event.ctrlKey || event.metaKey) return;
  const factor = keyFactor(event.key);
  if (factor) zoom(factor);
  else if (PAN_KEYS[event.key]) {
    const [x, y] = PAN_KEYS[event.key];
    setView(panBy(current(), rect(), x * PAN_PX, y * PAN_PX));
    remember();
    redraw(true);
  } else return;
  event.preventDefault();
}

// Safari zooms the page on a pinch unless its gesture events are refused. On a Mac they are
// also how it reports a pinch on the trackpad; fingers on a screen are handled as pointers.
let pinched = 1;
function refuse(event) {
  event.preventDefault();
  const scale = event.scale || 1;
  if (event.type === 'gesturechange' && !pointers.size && pointerType !== 'touch') {
    zoomOn(local(event), scale / pinched);
  }
  pinched = scale;
}

function measure() {
  const style = getComputedStyle(probe.value);
  safe = { left: parseFloat(style.paddingLeft) || 0, right: parseFloat(style.paddingRight) || 0 };
  size.width = root.value.clientWidth;
  size.height = root.value.clientHeight;
  redraw(true);
}

// Alternating fields and the blink change between updates; neither places anything again.
function tick() {
  if (document.hidden) return;
  const now = Date.now();
  // A replay draws only what moved: no clock, no blink, no changing fields.
  if (props.view.replay) return;
  clockNow.value = Math.floor(now / 1000) * 1000;
  if (!placement) return;
  const phase = alternatePhase(now);
  const blinks = props.pairs.length > 0
    || [...props.view.aircraft, ...props.online].some((item) => item.emergency);
  const step = blinks ? blinkStep(now) : 0;
  if (phase === clock.phase && step === clock.step) return;
  if (phase !== clock.phase) retag(phase);
  clock = { phase, step };
  schedule();
}

const visible = () => { if (!document.hidden) redraw(true); };

onMounted(() => {
  observer = new ResizeObserver(measure);
  observer.observe(root.value);
  measure();
  timer = setInterval(tick, 250);
  document.addEventListener('visibilitychange', visible);
  for (const type of ['gesturestart', 'gesturechange']) root.value.addEventListener(type, refuse);
  if (props.flight) frameFlight();
  stopLeaving = onLeave(remember);
  if (saved && saved.range !== props.range) emit('update:range', saved.range);
});
onBeforeUnmount(() => {
  remember();
  stopLeaving();
  observer.disconnect();
  clearInterval(timer);
  cancelAnimationFrame(frame);
  document.removeEventListener('visibilitychange', visible);
});

watch(() => [props.view, props.selected, props.line, props.pairs, props.online],
  () => redraw());
// The lines of the status block change the room it takes.
watch(() => block.value.map(({ key }) => key).join(), () => redraw(true));
// A lookup has named an aircraft.
watch(() => knownRegistrations.size, () => redraw());
// A new receiver position moves the map too.
watch(() => `${receiver.value?.lat},${receiver.value?.lon}`, () => redraw(true));
watch(() => [props.layers, props.covered, props.inset, props.phone, props.credit, data.value,
  props.filter],
  () => redraw(true));
watch(() => [props.flight?.id, props.flight?.points.length], () => {
  if (!props.flight) past = undefined;
  else if (props.flight.points.length) frameFlight();
  else past = undefined;
  places = new Map();
  onlinePlaces = new Map();
  redraw(true);
});

// Focus returns to whatever opened the legend.
let opener;
function openLegend(from) {
  opener = from;
  legend.value.open();
}
const legendClosed = () => opener?.focus();

function pixelsPerNm() {
  if (!size.width) return undefined;
  const screen = screenOf(current(), rect());
  return Math.abs(screen.at([1, 0]).x - screen.at([0, 0]).x);
}

defineExpose({
  reset, zoom, frame: frameAircraft, openLegend, pixelsPerNm,
});
</script>

<template>
  <div ref="root" class="radar" :style="{ '--inset': `${inset}px` }">
    <canvas ref="mapCanvas" aria-hidden="true"></canvas>
    <canvas ref="trafficCanvas" role="application" tabindex="0"
      :aria-label="`Radar scope. Plus and minus zoom, arrow keys move. ${phone
        ? 'Tap an aircraft for its details.' : 'Use the aircraft list to select.'}`"
      @keydown="pressed" @dblclick="doubled"
      @pointerdown="down" @pointermove="move" @pointerup="up" @pointercancel="up"
      @wheel.prevent="wheel"></canvas>
    <span ref="probe" class="radar-probe" aria-hidden="true"></span>
    <div class="radar-status">
      <p class="radar-block">
        <span v-for="line in block" :key="line.key">{{ line.text }}</span>
      </p>
      <p v-if="!receiver">No receiver location is set, so the scope has no center.</p>
      <p v-else-if="error">{{ error }}</p>
      <p v-else-if="data && !hasMap">No airspace map data.<br>Run <span>adsb-explorer -fetch-maps</span></p>
    </div>
    <RadarLegend ref="legend" :online="onlineAvailable" :source="source"
      @closed="legendClosed" />
    <p v-if="!credit" class="radar-note">
      NOT FOR NAVIGATION<span v-if="hasMap" :class="{ old: age > STALE_MAP_DAYS }">
        · FAA AIS · map {{ age }} d old</span>
    </p>
    <!-- With the online credit, the parts are stacked left of the two buttons. -->
    <p v-else class="radar-note credit stacked">
      <span>NOT FOR NAVIGATION</span><span class="sep"> · </span><span><a :href="source.url"
        target="_blank" rel="noopener">{{ source.title }}</a>{{ source.licence }}</span><template v-if="hasMap"><span
        class="sep"> · </span><span :class="{ old: age > STALE_MAP_DAYS }">FAA AIS · map {{ age }} d old</span></template>
    </p>
  </div>
</template>
