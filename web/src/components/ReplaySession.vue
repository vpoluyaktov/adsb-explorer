<script setup>
// A replay: the chooser, the bar and the clock. It hands the views what live data would.
import {
  computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch,
} from 'vue';
import { fetchReplay, fetchReplayActivity } from '../api.js';
import { assignColors } from '../colors.js';
import { load, save } from '../prefs.js';
import { changeOf, pixelSeconds } from '../replay/redraw.js';
import { createSession, parseSpeed, SPEEDS } from '../replay/session.js';
import ReplayChooser from './ReplayChooser.vue';
import '../styles/replay.css';

const props = defineProps({
  // {day} each time the chooser is asked for.
  request: { type: Object, required: true },
  mode: { type: String, required: true },
  receiver: { type: Object, default: undefined },
  // The live colors, so that an aircraft keeps its own.
  colors: { type: Map, required: true },
  // Pixels per nautical mile of the view shown.
  scale: { type: Function, required: true },
  // Height at the bottom taken by the sheet.
  bottom: { type: Number, default: 0 },
});
const emit = defineEmits(['view', 'height', 'close', 'signed-out']);

// The least time between frames: at most 10 draws a second in 2D, and 5 in 3D, the pace of
// its live gliding, and on the radar, which places its tags anew each time.
const MIN_DELAY_MS = { '3d': 200, radar: 200 };
const DEFAULT_DELAY_MS = 100;
const IDLE_DELAY_MS = 250;
const FIGURES_MS = 1000;
const SETTLE_MS = 250;
const NOTICE_MS = 4000;

const choosing = ref(true);
const skipQuiet = ref(load('replay.skip') !== 'off');
const speed = ref(parseSpeed(load('replay.speed')));
// What the bar shows; undefined until a replay was started.
const bar = shallowRef();
const counts = shallowRef([]);
const notice = ref('');
const root = ref();

let session;
let chosen;
let zone;
let timer;
let settle;
let noticeTimer;
let observer;
let skipped;
let previousWall;
let drawn;
let drawnAt = 0;
let listedAt = 0;
let listed = '';
let painted = new Map();

const iso = (t) => new Date(t * 1000).toISOString().replace('.000Z', 'Z');
const format = (t, options) => new Intl.DateTimeFormat(undefined, { timeZone: zone, ...options })
  .format(t * 1000);
const dateText = (t) => format(t, { month: 'short', day: 'numeric' });
const clockText = (t) => format(t, { hour: '2-digit', minute: '2-digit', second: '2-digit' });
const shortText = (t) => format(t, { hour: '2-digit', minute: '2-digit' });

// force: the list is wanted now and not at its own slower pace.
function show(aircraft, trails, force = false) {
  painted = assignColors(painted.size ? painted : props.colors, aircraft.map((item) => item.hex),
    [...trails.keys()]);
  drawn = aircraft;
  drawnAt = performance.now();
  const present = aircraft.map((item) => item.hex).join();
  const figures = force || present !== listed || drawnAt - listedAt >= FIGURES_MS;
  if (figures) {
    listed = present;
    listedAt = drawnAt;
  }
  emit('view', {
    connection: 'live', decoder: { ok: true }, receiver: props.receiver, aircraft, trails, colors: painted, replay: true,
  }, figures);
}

function updateBar() {
  const {
    from, to, t, playing, error,
  } = session.state;
  const next = {
    from, to, t: Math.floor(t), playing, error, waiting: !error && !session.ready(),
  };
  if (!bar.value || Object.keys(next).some((key) => next[key] !== bar.value[key])) {
    bar.value = next;
  }
}

function announceSkip() {
  const { skipped: now } = session.state;
  if (!now || now === skipped) return;
  skipped = now;
  notice.value = `Skipped a quiet time, now ${shortText(now.to)}`;
  clearTimeout(noticeTimer);
  noticeTimer = setTimeout(() => { notice.value = ''; }, NOTICE_MS);
}

// Draws the frame of now if anything on it moved, and returns it.
function publish(force = false) {
  const frame = session.frame();
  if (frame) {
    const change = changeOf(drawn, frame.aircraft, props.scale() ?? 1);
    if (force || change === 'move'
      || (change === 'values' && performance.now() - drawnAt >= FIGURES_MS)) {
      show(frame.aircraft, frame.trails, force);
    }
  }
  announceSkip();
  updateBar();
  return frame;
}

// Runs only while time passes: nothing is scheduled while paused, loading or hidden.
function run(frame) {
  clearTimeout(timer);
  timer = undefined;
  if (!session.state.playing || !session.ready() || document.hidden) {
    previousWall = undefined;
    return;
  }
  previousWall ??= performance.now();
  const moves = frame ? pixelSeconds(frame.aircraft, session.state.speed, props.scale() ?? 1) * 1000
    : IDLE_DELAY_MS;
  const least = MIN_DELAY_MS[props.mode] ?? DEFAULT_DELAY_MS;
  timer = setTimeout(tick, Math.max(least, Math.min(IDLE_DELAY_MS, moves)));
}

function tick() {
  const now = performance.now();
  // A device that slept does not jump ahead.
  const passed = Math.min(1, (now - previousWall) / 1000);
  previousWall = now;
  if (!settle) {
    session.advance(passed);
    session.ensure();
  }
  // Where it stops, the list catches up with the maps.
  run(publish(!session.state.playing));
}

function changed() {
  if (session) run(publish());
}

function seek(t) {
  session.seek(t);
  skipped = undefined;
  notice.value = '';
  drawn = undefined;
  // Only the place that the slider comes to rest at is loaded.
  clearTimeout(settle);
  settle = setTimeout(() => {
    settle = undefined;
    session.ensure();
    run(publish());
  }, SETTLE_MS);
  run(publish(true));
}

function pause() {
  if (!session?.state.playing) return;
  session.pause();
  run(publish(true));
}

function toggle() {
  if (session.state.playing) {
    pause();
    return;
  }
  session.play();
  session.ensure();
  run(publish(true));
}

function retry() {
  session.retry();
  run(publish());
}

function setSpeed(value) {
  speed.value = parseSpeed(value);
  save('replay.speed', speed.value);
  if (!session) return;
  session.state.speed = speed.value;
  session.ensure();
  run(publish());
}

function setSkip(value) {
  skipQuiet.value = value;
  save('replay.skip', value ? 'on' : 'off');
  if (session) session.state.skipQuiet = value;
}

async function loadRange(a, b, signal) {
  const response = await fetchReplay(iso(a), iso(b), signal);
  if (response.status === 401) emit('signed-out');
  if (!response.ok) throw new Error(`HTTP ${response.status}`);
  return response.json();
}

// Without it the slider has no picture and empty stretches are asked for too.
async function activityOf(from, to) {
  try {
    const response = await fetchReplayActivity(iso(from), iso(to));
    if (!response.ok) throw new Error(`HTTP ${response.status}`);
    return await response.json();
  } catch (err) {
    console.warn('loading the replay activity failed:', err);
    return undefined;
  }
}

let started = 0;

async function start(range) {
  choosing.value = false;
  chosen = range.chosen;
  zone = range.zone;
  session?.stop();
  session = undefined;
  clearTimeout(timer);
  clearTimeout(settle);
  settle = undefined;
  drawn = undefined;
  painted = new Map();
  counts.value = [];
  notice.value = '';
  bar.value = {
    from: range.from, to: range.to, t: range.from, playing: true, error: '', waiting: true,
  };
  // Nothing live stays on the maps while the replay loads.
  show([], new Map(), true);
  nextTick(() => root.value?.querySelector('.replay-play').focus());
  started += 1;
  const id = started;
  const activity = await activityOf(range.from, range.to);
  if (id !== started) return;
  counts.value = activity?.counts ?? [];
  session = createSession({
    from: range.from,
    to: range.to,
    activity,
    speed: speed.value,
    skipQuiet: skipQuiet.value,
    load: loadRange,
    changed,
  });
  if (props.mode === 'raw') session.pause();
  session.ensure();
  run(publish(true));
}

function leave() {
  emit('close');
  // The bar goes with its buttons; the keyboard goes on from the one that opens a replay.
  document.querySelector('.pill-button')?.focus();
}

function cancel() {
  choosing.value = false;
  if (bar.value) return;
  emit('close');
  document.querySelector('.pill-button')?.focus();
}

// The bars of the activity, one for each step, in a box one unit wide each and 10 high.
const activityPath = computed(() => {
  const most = Math.max(1, ...counts.value);
  return counts.value.map((count, i) => (count
    ? `M${i} 10v-${(2 + (8 * count) / most).toFixed(1)}h1v${(2 + (8 * count) / most).toFixed(1)}z` : ''))
    .join('');
});

// Said when the time is set or stops, not all the while it runs.
const spoken = ref('');
watch(() => [bar.value?.playing, bar.value?.t], ([playing], previous) => {
  if (!bar.value) return;
  if (!playing || previous?.[0] !== playing || !spoken.value) spoken.value = clockText(bar.value.t);
});

function space(event) {
  if (event.key !== ' ' || event.defaultPrevented || choosing.value || !session
    || props.mode === 'raw' || event.repeat) return;
  // Buttons and boxes use the key themselves.
  if (event.target.closest('button, select, textarea, dialog, input:not([type="range"]), a')) return;
  event.preventDefault();
  toggle();
}

function visibility() {
  if (document.hidden) pause();
  else if (session) run(publish(true));
}

watch(() => props.request, () => {
  pause();
  choosing.value = true;
});
watch(() => props.mode, (mode, previous) => {
  if (mode === 'raw') pause();
  else if (session && previous !== 'raw') {
    drawn = undefined;
    run(publish(true));
  }
});
watch(root, (element) => {
  observer?.disconnect();
  if (!element) {
    emit('height', 0);
    return;
  }
  observer = new ResizeObserver(() => emit('height', element.offsetHeight));
  observer.observe(element);
});

onMounted(() => {
  document.addEventListener('keydown', space);
  document.addEventListener('visibilitychange', visibility);
});
onBeforeUnmount(() => {
  started += 1;
  document.removeEventListener('keydown', space);
  document.removeEventListener('visibilitychange', visibility);
  observer?.disconnect();
  clearTimeout(timer);
  clearTimeout(settle);
  clearTimeout(noticeTimer);
  session?.stop();
  emit('height', 0);
  emit('view', undefined);
});

defineExpose({ pause });
</script>

<template>
  <ReplayChooser v-if="choosing" :day="request.day" :chosen="chosen" :skip-quiet="skipQuiet"
    @update:skip-quiet="setSkip" @start="start" @cancel="cancel"
    @signed-out="emit('signed-out')" />
  <section v-if="bar && mode !== 'raw'" ref="root" class="replay-bar" aria-label="Replay"
    :class="{ lifted: bottom > 0 }" :style="{ bottom: `${bottom}px` }">
    <div class="replay-state" role="status">
      <p v-if="bar.error" class="replay-error">
        Loading failed ({{ bar.error }}).
        <button type="button" @click="retry">Retry</button>
      </p>
      <p v-else-if="bar.waiting"><span class="replay-spinner" aria-hidden="true"></span>Loading…</p>
      <p v-else-if="notice">{{ notice }}</p>
      <p v-else-if="bar.t >= bar.to">End of the range</p>
    </div>
    <div class="replay-row">
      <p class="replay-when">
        <span class="replay-mark">Replay</span>
        <span class="replay-date">{{ dateText(bar.t) }}</span>
        <time class="replay-time">{{ clockText(bar.t) }}</time>
      </p>
      <select class="replay-speed" aria-label="Speed" :value="speed"
        @change="setSpeed($event.target.value)">
        <option v-for="value in SPEEDS" :key="value" :value="value">{{ value }}×</option>
      </select>
      <button type="button" class="replay-choose" aria-label="Choose day and times"
        aria-haspopup="dialog" @click="pause(); choosing = true">
        <svg viewBox="0 0 24 24" width="22" height="22" aria-hidden="true">
          <path d="M4 6h16v15H4zM4 11h16M8 3v5M16 3v5" />
        </svg>
      </button>
      <button type="button" class="replay-live" @click="leave">Back to live</button>
    </div>
    <div class="replay-row replay-controls">
      <button type="button" aria-label="Back 1 minute" @click="seek(session.state.t - 60)">
        <svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true">
          <path d="M11 6l-7 6 7 6zM20 6l-7 6 7 6z" />
        </svg>
      </button>
      <button type="button" class="replay-play" :aria-label="bar.playing ? 'Pause' : 'Play'"
        @click="toggle">
        <svg viewBox="0 0 24 24" width="22" height="22" aria-hidden="true">
          <path :d="bar.playing ? 'M7 5h3v14H7zM14 5h3v14h-3z' : 'M7 4l13 8-13 8z'" />
        </svg>
      </button>
      <button type="button" aria-label="Forward 1 minute" @click="seek(session.state.t + 60)">
        <svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true">
          <path d="M13 6l7 6-7 6zM4 6l7 6-7 6z" />
        </svg>
      </button>
      <div class="replay-slider">
        <svg :viewBox="`0 0 ${Math.max(1, counts.length)} 10`" preserveAspectRatio="none"
          aria-hidden="true">
          <path :d="activityPath" />
        </svg>
        <input type="range" aria-label="Time of the replay" :min="bar.from" :max="bar.to" step="10"
          :value="bar.t" :aria-valuetext="spoken"
          @input="seek(Number($event.target.value)); spoken = clockText(bar.t)">
      </div>
    </div>
  </section>
</template>
