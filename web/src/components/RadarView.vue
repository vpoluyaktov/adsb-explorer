<script setup>
import {
  computed, onBeforeUnmount, onMounted, reactive, ref, watch,
} from 'vue';
import { useAirspace } from '../composables/useAirspace.js';
import { thinLabels } from '../labels.js';
import { hasPosition } from '../lib.js';
import { emptyMap, prepareMap } from '../radar/airspace.js';
import {
  COLORS, drawFlight, drawGap, drawMap, drawPairLine, drawTraffic, FONT, gapBox,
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
import { gapAnchor, gapText, keepWithin } from '../proximity.js';
import { pickNearest } from '../map3d/math.js';
import { EMERGENCY_COLOR } from '../colors.js';
import { smoothPath } from '../smooth.js';
import {
  forgetView, loadView, onLeave, saveView,
} from '../prefs.js';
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
  pairs: { type: Array, required: true },
  // The phone layout: no controls on the scope, so the range is written there.
  compact: { type: Boolean, default: false },
  shownRange: { type: Number, default: 0 },
  // Dim targets, with a data block only when selected.
  online: { type: Array, default: () => [] },
  credit: { type: Boolean, default: false },
});
// update:range is the live range, to remember; shown is what is on screen now.
const emit = defineEmits(['select', 'update:range', 'shown', 'signed-out', 'moved']);

// Room the controls take at the bottom of the scope.
// compact: just above the note line, as only two buttons lie over that corner.
// stacked: a desktop window too narrow to have the bar and the view controls in one row.
const CONTROLS_PX = { desk: 62, stacked: 112, compact: 22 };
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
    unsaved = true;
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
  let controls = window.innerWidth < 1380 ? CONTROLS_PX.stacked : CONTROLS_PX.desk;
  if (props.compact) controls = CONTROLS_PX.compact;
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
function controlBoxes(selector = '.radar-bar, .map-controls .button-row, .near-notice, '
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
  for (const target of placement.targets) {
    target.lines = tagLines(target.item, { ...target.options, phase });
  }
}

// The blink only repaints: placing the blocks is the costly part.
function paintTraffic(context) {
  const soft = blinkStep(Date.now()) ? 0.75 : 1;
  const {
    targets, onlineMarks, blocks, gaps, fontSize, lineHeight, flight,
  } = placement;
  for (const target of targets) {
    target.soft = soft;
    target.blink = target.emergency ? soft : 1;
  }
  drawTraffic(context, {
    ...size, targets, onlineMarks, blocks, labels, fontSize, lineHeight,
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
  context.font = `${fontSize}px ${FONT}`;
  const charWidth = context.measureText('0').width;
  const targets = [];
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
      selected, type: knownTypes.get(item.hex), phase, near,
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
      width: Math.ceil(tagColumns(item, options) * charWidth) + 2,
      height: lines.length * lineHeight,
      dots: historyDots(props.view.trails.get(item.hex)).map((p) => screen.at(project(p.lat, p.lon))),
      ahead: offset && screen.at([position[0] + offset[0], position[1] + offset[1]]),
    });
  }
  const onlineMarks = [];
  for (const item of props.online) {
    if (!passesFilter(item, props.filter, props.selected)) continue;
    const at = screen.at(project(item.lat, item.lon));
    if (at.x < -40 || at.y < -40 || at.x > size.width + 40 || at.y > size.height + 40) continue;
    const selected = item.hex === props.selected;
    const emergency = Boolean(emergencyCode(item));
    let color = selected ? COLORS.selected : COLORS.online;
    if (emergency) color = COLORS.emergency;
    const mark = {
      hex: item.hex, ...at, color, symbol: selected ? 'square' : 'dot',
    };
    if (!selected) {
      onlineMarks.push(mark);
      continue;
    }
    const options = { selected, type: item.type, phase };
    const lines = tagLines(item, options);
    targets.push({
      ...mark,
      // Its symbol stays dim, its block readable.
      dim: false,
      emergency,
      lines,
      item,
      options,
      forced: true,
      width: Math.ceil(tagColumns(item, options) * charWidth) + 2,
      height: lines.length * lineHeight,
      dots: [],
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
  const placed = placeBlocks(inside, {
    ...area, bottom: Math.max(area.bottom, size.height - props.inset - 4), obstacles: [...controlBoxes(), ...gaps.filter((gap) => gap.written).map((gap) => gap.box)], symbols: targets,
  }, places, props.phone ? 22 : 26);
  places = placed.places;
  picks = targets.map((t) => ({ hex: t.hex, x: t.x, y: t.y, box: placed.blocks.get(t.hex)?.box }));
  onlinePicks = onlineMarks;
  placement = {
    targets,
    onlineMarks,
    blocks: placed.blocks,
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
      // Compass numbers under the two buttons are left out.
      covered: controlBoxes('.phone-buttons, .radar-note.stacked'),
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
  // An own aircraft wins over an online one.
  return pickNearest(picks, at, PICK_PX) ?? pickNearest(onlinePicks, at, PICK_PX);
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

function wheel(event) {
  setView(zoomAt(current(), rect(), local(event), Math.exp(-event.deltaY * 0.0015)));
  clearTimeout(wheelEnd);
  wheelEnd = setTimeout(remember, WHEEL_END_MS);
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

// Alternating fields and the blink change between updates; neither places anything again.
function tick() {
  if (document.hidden || !placement) return;
  const now = Date.now();
  const phase = alternatePhase(now);
  const blinks = props.pairs.length > 0 || props.view.aircraft.some((item) => item.emergency);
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
  root.value.addEventListener('gesturestart', refuse);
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

watch(() => [props.view, props.selected, props.filter, props.line, props.pairs, props.online],
  () => redraw());
// A new receiver position moves the map too.
watch(() => `${receiver.value?.lat},${receiver.value?.lon}`, () => redraw(true));
watch(() => [props.layers, props.covered, props.inset, props.phone, props.credit, data.value],
  () => redraw(true));
watch(() => [props.flight?.id, props.flight?.points.length], () => {
  if (!props.flight) past = undefined;
  else if (props.flight.points.length) frameFlight();
  else past = undefined;
  places = new Map();
  redraw(true);
});

// Focus returns to whatever opened the legend.
let opener;
function openLegend(from) {
  opener = from;
  legend.value.open();
}
const legendClosed = () => opener?.focus();

defineExpose({
  reset, zoom, frame: frameAircraft, openLegend,
});
</script>

<template>
  <div ref="root" class="radar" :style="{ '--inset': `${inset}px` }">
    <canvas ref="mapCanvas" aria-hidden="true"></canvas>
    <canvas ref="trafficCanvas" role="img" aria-label="Radar scope. Use the aircraft list to select."
      @pointerdown="down" @pointermove="move" @pointerup="up" @pointercancel="up"
      @wheel.prevent="wheel"></canvas>
    <span ref="probe" class="radar-probe" aria-hidden="true"></span>
    <div class="radar-status">
      <p v-if="compact" class="radar-scale">{{ Math.round(shownRange) }} nm</p>
      <p v-if="filterActive(filter)" class="radar-filter">{{ filterText(filter) }}</p>
      <p v-if="!receiver">No receiver location is set, so the scope has no center.</p>
      <p v-else-if="error">{{ error }}</p>
      <p v-else-if="data && !hasMap">No airspace map data.<br>Run <span>adsb-explorer -fetch-maps</span></p>
    </div>
    <RadarLegend ref="legend" :compact="compact" @closed="legendClosed" />
    <p v-if="!credit" class="radar-note">
      NOT FOR NAVIGATION<span v-if="hasMap" :class="{ old: age > STALE_MAP_DAYS }">
        · FAA AIS · map {{ age }} d old</span>
    </p>
    <!-- With the online credit, the phone stacks the parts left of its two buttons. -->
    <p v-else class="radar-note credit" :class="{ stacked: compact }">
      <span>NOT FOR NAVIGATION</span><span class="sep"> · </span><span><a href="https://adsb.lol"
        target="_blank" rel="noopener">adsb.lol</a> (ODbL)</span><template v-if="hasMap"><span
        class="sep"> · </span><span :class="{ old: age > STALE_MAP_DAYS }">FAA AIS · map {{ age }} d old</span></template>
    </p>
  </div>
</template>
