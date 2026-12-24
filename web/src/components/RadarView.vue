<script setup>
import {
  computed, onBeforeUnmount, onMounted, reactive, ref, watch,
} from 'vue';
import { useAirspace } from '../composables/useAirspace.js';
import { hasPosition } from '../lib.js';
import { emptyMap, prepareMap } from '../radar/airspace.js';
import {
  COLORS, drawFlight, drawMap, drawTraffic, FONT,
} from '../radar/draw.js';
import {
  directionOffset, filterActive, filterText, historyDots, mapAgeDays, passesFilter, STALE_MAP_DAYS,
} from '../radar/features.js';
import { placeBlocks } from '../radar/placement.js';
import {
  panBy, projection, RANGE, screenOf, viewAround, zoomAt,
} from '../radar/projection.js';
import {
  alternatePhase, emergencyCode, isDimmed, tagColumns, tagLines, targetSymbol,
} from '../radar/tags.js';
import { EMERGENCY_COLOR } from '../colors.js';
import { smoothPath } from '../smooth.js';
import { knownTypes } from '../types.js';
import RadarLegend from './RadarLegend.vue';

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
});
// update:range is the live range, to remember; shown is what is on screen now.
const emit = defineEmits(['select', 'update:range', 'shown', 'signed-out']);

// Room the controls take at the bottom of the scope.
const CONTROLS_PX = { phone: 112, desk: 62, short: 18 };
const PICK_PX = 24;

const root = ref();
const mapCanvas = ref();
const trafficCanvas = ref();
const probe = ref();
const legend = ref();
const legendButton = ref();
const size = reactive({ width: 0, height: 0 });
const { data, error } = useAirspace(() => emit('signed-out'));
const blinkQuery = window.matchMedia('(prefers-reduced-motion: reduce)');

// The live view and, while a past flight is shown, its own; panning one leaves the other.
let live = { e: 0, n: 0, range: props.range };
let past;
let safe = { top: 0, left: 0, right: 0 };
let places = new Map();
let picks = [];
let prepared = emptyMap();
let preparedFor = '';
let frame = 0;
let mapDirty = true;
let timer;
let observer;
let clock = '';
// Names and compass numbers of the map as last drawn.
let labels = [];
let shown;

const receiver = computed(() => props.view.receiver);
const age = computed(() => mapAgeDays(data.value?.fetched_at, Date.now()));
const hasMap = computed(() => Boolean(data.value?.available));
const center = () => receiver.value || { lat: 0, lon: 0 };

const current = () => (props.flight ? past || live : live);
function setView(next) {
  if (props.flight) past = next;
  else {
    live = next;
    if (next.range !== props.range) emit('update:range', next.range);
  }
}

function rect() {
  let controls = props.phone ? CONTROLS_PX.phone : CONTROLS_PX.desk;
  // A phone on its side is too short to keep the scope clear of them.
  if (props.phone && size.width > size.height) controls = CONTROLS_PX.short;
  return {
    left: safe.left + 2,
    top: 2,
    right: size.width - safe.right - 2,
    bottom: Math.max(120, size.height - props.covered - controls),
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
function controlBoxes() {
  const origin = root.value.getBoundingClientRect();
  return [...root.value.parentElement.querySelectorAll('.radar-bar, .map-controls .button-row, .radar-legend-button')]
    .map((element) => {
      const box = element.getBoundingClientRect();
      return {
        x: box.left - origin.left, y: box.top - origin.top, width: box.width, height: box.height,
      };
    });
}

function traffic(context, screen, project) {
  const now = Date.now();
  const phase = alternatePhase(now);
  const soft = !blinkQuery.matches && Math.floor(now / 700) % 2 ? 0.75 : 1;
  const fontSize = props.phone ? 12.5 : 12;
  const lineHeight = fontSize + 2;
  context.font = `${fontSize}px ${FONT}`;
  const charWidth = context.measureText('0').width;
  const targets = [];
  for (const item of props.view.aircraft) {
    if (!hasPosition(item) || !passesFilter(item, props.filter, props.selected)) continue;
    const position = project(item.lat, item.lon);
    const at = screen.at(position);
    if (at.x < -40 || at.y < -40 || at.x > size.width + 40 || at.y > size.height + 40) continue;
    const selected = item.hex === props.selected;
    const emergency = Boolean(emergencyCode(item));
    const options = { selected, type: knownTypes.get(item.hex), phase };
    const lines = tagLines(item, options);
    const offset = directionOffset(item, props.line);
    let color = selected ? COLORS.selected : COLORS.tag;
    if (emergency) color = COLORS.emergency;
    targets.push({
      hex: item.hex,
      ...at,
      color,
      emergency,
      blink: emergency ? soft : 1,
      dim: isDimmed(item),
      symbol: targetSymbol(item, selected),
      lines,
      forced: selected || emergency,
      width: Math.ceil(tagColumns(item, options) * charWidth) + 2,
      height: lines.length * lineHeight,
      dots: historyDots(props.view.trails.get(item.hex)).map((p) => screen.at(project(p.lat, p.lon))),
      ahead: offset && screen.at([position[0] + offset[0], position[1] + offset[1]]),
    });
  }
  const area = rect();
  // Blocks of targets off the scope would only be dragged to its edge.
  const inside = targets.filter((t) => t.x >= area.left && t.x <= area.right
    && t.y >= area.top && t.y <= size.height - props.inset);
  const placed = placeBlocks(inside, {
    ...area, bottom: Math.max(area.bottom, size.height - props.inset - 4), obstacles: controlBoxes(), symbols: targets,
  }, places, props.phone ? 22 : 26);
  places = placed.places;
  drawTraffic(context, {
    ...size, targets, blocks: placed.blocks, labels, fontSize, lineHeight,
  });
  picks = targets.map((t) => ({ hex: t.hex, x: t.x, y: t.y, box: placed.blocks.get(t.hex)?.box }));
  if (props.flight) {
    drawFlight(context, { ...flightShapes(screen, project), fontSize, width: size.width });
  }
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
    });
    // For checking that traffic updates leave the map alone.
    root.value.dataset.mapDraws = Number(root.value.dataset.mapDraws || 0) + 1;
    root.value.dataset.mapMs = (performance.now() - started).toFixed(1);
  }
  const started = performance.now();
  traffic(over, screen, projection(center()));
  root.value.dataset.trafficMs = (performance.now() - started).toFixed(1);
}

function redraw(map = false) {
  mapDirty ||= map;
  frame ||= requestAnimationFrame(paint);
}

// Frames a past flight; without a track the view stays.
function frameFlight() {
  if (!props.flight?.points.length) return;
  const project = projection(center());
  past = viewAround(props.flight.points.map((p) => project(p.lat, p.lon)));
  redraw(true);
}

function reset() {
  if (props.flight) frameFlight();
  else {
    live = { e: 0, n: 0, range: RANGE.initial };
    emit('update:range', RANGE.initial);
    redraw(true);
  }
}

function zoom(factor) {
  const area = rect();
  const middle = { x: (area.left + area.right) / 2, y: (area.top + area.bottom) / 2 };
  setView(zoomAt(current(), area, middle, factor));
  redraw(true);
}

// Gestures: one finger or the mouse pans, two pinch; a press that does not move selects.
const pointers = new Map();
let moved = 0;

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
  const inBox = ({ box }) => box && at.x >= box.x - 6 && at.x <= box.x + box.width + 6
    && at.y >= box.y - 6 && at.y <= box.y + box.height + 6;
  const hit = picks.findLast(inBox);
  if (hit) return hit.hex;
  const nearest = picks.map((p) => ({ hex: p.hex, d: Math.hypot(p.x - at.x, p.y - at.y) }))
    .sort((a, b) => a.d - b.d)[0];
  return nearest && nearest.d <= PICK_PX ? nearest.hex : undefined;
}

function up(event) {
  if (!pointers.has(event.pointerId)) return;
  pointers.delete(event.pointerId);
  if (event.type === 'pointerup' && !pointers.size && moved <= 6) {
    const hex = pick(local(event));
    if (hex) emit('select', hex);
  }
}

function wheel(event) {
  setView(zoomAt(current(), rect(), local(event), Math.exp(-event.deltaY * 0.0015)));
  redraw(true);
}

// Safari zooms the page on a pinch unless its gesture events are refused.
const refuse = (event) => event.preventDefault();

function measure() {
  const style = getComputedStyle(probe.value);
  safe = { left: parseFloat(style.paddingLeft) || 0, right: parseFloat(style.paddingRight) || 0 };
  size.width = root.value.clientWidth;
  size.height = root.value.clientHeight;
  redraw(true);
}

// Alternating fields and the emergency blink change between updates.
function tick() {
  if (document.hidden) return;
  const now = Date.now();
  const blinking = !blinkQuery.matches && props.view.aircraft.some((item) => item.emergency);
  const next = `${alternatePhase(now)},${blinking ? Math.floor(now / 700) % 2 : 0}`;
  if (next !== clock) {
    clock = next;
    redraw();
  }
}

const visible = () => { if (!document.hidden) redraw(true); };

onMounted(() => {
  observer = new ResizeObserver(measure);
  observer.observe(root.value);
  measure();
  timer = setInterval(tick, 350);
  document.addEventListener('visibilitychange', visible);
  root.value.addEventListener('gesturestart', refuse);
  if (props.flight) frameFlight();
});
onBeforeUnmount(() => {
  observer.disconnect();
  clearInterval(timer);
  cancelAnimationFrame(frame);
  document.removeEventListener('visibilitychange', visible);
});

watch(() => [props.view, props.selected, props.filter, props.line], () => redraw());
// A new receiver position moves the map too.
watch(() => `${receiver.value?.lat},${receiver.value?.lon}`, () => redraw(true));
watch(() => [props.layers, props.covered, props.inset, props.phone, data.value], () => redraw(true));
watch(() => [props.flight?.id, props.flight?.points.length], () => {
  if (!props.flight) past = undefined;
  else if (props.flight.points.length) frameFlight();
  else past = undefined;
  places = new Map();
  redraw(true);
});

defineExpose({ reset, zoom });
</script>

<template>
  <div ref="root" class="radar" :style="{ '--inset': `${inset}px` }">
    <canvas ref="mapCanvas" aria-hidden="true"></canvas>
    <canvas ref="trafficCanvas" role="img" aria-label="Radar scope. Use the aircraft list to select."
      @pointerdown="down" @pointermove="move" @pointerup="up" @pointercancel="up"
      @wheel.prevent="wheel"></canvas>
    <span ref="probe" class="radar-probe" aria-hidden="true"></span>
    <div class="radar-status">
      <p v-if="filterActive(filter)" class="radar-filter">{{ filterText(filter) }}</p>
      <p v-if="!receiver">No receiver location is set, so the scope has no center.</p>
      <p v-else-if="error">{{ error }}</p>
      <p v-else-if="data && !hasMap">No airspace map data.<br>Run <span>adsb-explorer -fetch-maps</span></p>
    </div>
    <button ref="legendButton" type="button" class="radar-legend-button" aria-haspopup="dialog"
      @click="legend.open()">
      Legend
    </button>
    <RadarLegend ref="legend" @closed="legendButton.focus()" />
    <p class="radar-note">
      NOT FOR NAVIGATION<span v-if="hasMap" :class="{ old: age > STALE_MAP_DAYS }">
        · FAA AIS · map {{ age }} d old</span>
    </p>
  </div>
</template>
