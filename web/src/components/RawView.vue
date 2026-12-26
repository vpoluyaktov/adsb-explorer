<script setup>
import {
  computed, nextTick, onBeforeUnmount, onMounted, ref, watch,
} from 'vue';
import { useRawStream } from '../composables/useRawStream.js';
import {
  addedAbove, newCount, shownMessages, visibleRange,
} from '../raw/buffer.js';
import {
  countOf, countShares, isEmergency, kindKey, kindName, KINDS, partName, rateText, senderName,
  signalBars, splitHex, timeText,
} from '../raw/format.js';
import HexParts from './HexParts.vue';
import '../styles/raw.css';

const props = defineProps({
  view: { type: Object, required: true },
  selected: { type: String, default: undefined },
  // Height at the bottom taken by the sheet and the view switch.
  inset: { type: Number, default: 0 },
  // Whether the user has the button that starts the decoder.
  canControl: { type: Boolean, default: false },
});
const emit = defineEmits(['select', 'signed-out']);

// Above this width a message fits on one line.
const WIDE_PX = 760;
const ROW_PX = { wide: 40, narrow: 68 };
// New rows slide in from at most this far above, however many arrived.
const SLIDE_ROWS = 2;
const SLIDE_MS = 300;

const { buffer, status, setHeld } = useRawStream(() => emit('signed-out'));

const kind = ref('');
const selectedOnly = ref(false);
const paused = ref(false);
const scrolled = ref(false);
const open = ref();
const root = ref();
const list = ref();
const space = ref();
const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)');
// The message under the finger, which may move before the click arrives.
let pressed;
const scrollTop = ref(0);
const height = ref(0);
const wide = ref(false);
let observer;

const rowPx = computed(() => ROW_PX[wide.value ? 'wide' : 'narrow']);
const filter = computed(() => ({
  kind: kind.value,
  hex: selectedOnly.value ? props.selected : undefined,
}));
const shown = computed(() => shownMessages(buffer.value, filter.value));
const arrived = computed(() => newCount(buffer.value, filter.value));
const rows = computed(() => {
  const { first, last } = visibleRange(shown.value.length, rowPx.value, scrollTop.value,
    height.value);
  return shown.value.slice(first, last).map((message, i) => ({
    message, top: (first + i) * rowPx.value,
  }));
});
const callsigns = computed(() => new Map(props.view.aircraft
  .filter((item) => item.flight).map((item) => [item.hex, item.flight])));
const shares = computed(() => countShares(status.value.counts));
const selectedName = computed(() => (props.selected
  ? callsigns.value.get(props.selected) || props.selected.toUpperCase() : ''));

// The sparkline: one point per batch, newest at the right.
const spark = computed(() => {
  const { rates } = status.value;
  const most = Math.max(10, ...rates);
  const step = 59 / Math.max(1, rates.length - 1);
  return rates.map((rate, i) => `${(i * step).toFixed(1)},${(19 - (rate / most) * 18).toFixed(1)}`)
    .join(' ');
});

const notice = computed(() => ({
  off: ['Raw data is not set up', 'This server is not connected to the messages of its receiver. See “Raw data” in the README.'],
  released: props.canControl
    ? ['The receiver is released', 'Another program may be using it. Press “Start decoder” to see messages again.']
    : ['The receiver is paused by the owner', 'Messages appear here when it is started again.'],
  connecting: status.value.full
    ? ['Too many screens are watching', 'Raw data can be open on five at once. Close it on one of them; this one keeps trying.']
    : ['Connecting…', 'Waiting for the receiver.'],
  error: ['No raw data', status.value.error || 'The receiver could not be read.'],
}[status.value.state]));
const quiet = computed(() => {
  if (shown.value.length) return undefined;
  if (notice.value) return notice.value;
  if (selectedOnly.value) return [`Nothing from ${selectedName.value} yet`, 'Its messages appear here as they are received.'];
  if (kind.value) return [`No “${kindName(kind.value)}” messages yet`, 'They appear here as they are received.'];
  return ['Listening…', 'No messages yet.'];
});

watch(() => paused.value || scrolled.value, setHeld);
watch(() => props.selected, (hex) => { if (!hex) selectedOnly.value = false; });

// After the rows are patched and before they are painted: start them where they were and
// let them move down. Only the container is transformed.
watch(() => buffer.value.messages, (messages, previous) => {
  if (buffer.value.held || reducedMotion.matches) return;
  const added = addedAbove(messages, previous, filter.value);
  if (!added) return;
  const distance = Math.min(added, SLIDE_ROWS) * rowPx.value;
  space.value?.animate([{ transform: `translateY(-${distance}px)` }, { transform: 'none' }],
    { duration: SLIDE_MS, easing: 'ease-out' });
}, { flush: 'post' });

function tap(event) {
  const n = event.target.closest('.raw-row')?.dataset.n;
  const message = pressed ?? rows.value.find((row) => String(row.message.n) === n)?.message;
  pressed = undefined;
  if (message) show(message);
}

function toTop() {
  if (list.value) list.value.scrollTop = 0;
  scrollTop.value = 0;
  scrolled.value = false;
}

function jump() {
  paused.value = false;
  toTop();
}

function onScroll() {
  scrollTop.value = list.value.scrollTop;
  scrolled.value = scrollTop.value > 8;
}

// A new filter starts at the newest.
function setKind(next) {
  kind.value = next === kind.value ? '' : next;
  toTop();
}

function toggleSelectedOnly() {
  selectedOnly.value = !selectedOnly.value;
  toTop();
}

async function show(message) {
  open.value = message;
  if (message.icao && callsignOrPresent(message.icao)) emit('select', message.icao);
  await nextTick();
  root.value.querySelector('.raw-close')?.focus();
}

const callsignOrPresent = (hex) => props.view.aircraft.some((item) => item.hex === hex);

const strength = (rssi) => ['', 'weak', 'fair', 'good', 'strong'][signalBars(rssi)];

const bitsText = ([from, to]) => (from === to ? `bit ${from}` : `bits ${from}–${to}`);

const legend = computed(() => (open.value
  ? splitHex(open.value.hex, open.value.df).map(({ part }) => [part, partName(part, open.value.df)])
  : []));

onMounted(() => {
  observer = new ResizeObserver(() => {
    wide.value = list.value.clientWidth >= WIDE_PX;
    height.value = list.value.clientHeight;
  });
  observer.observe(list.value);
});
onBeforeUnmount(() => observer.disconnect());
</script>

<template>
  <div ref="root" class="raw" :class="{ wide, split: open }" :style="{ '--inset': `${inset}px` }"
    @keydown.escape="open = undefined">
    <div class="raw-head">
      <p class="raw-rate">
        <strong>{{ rateText(status.perSecond) }}</strong>
        <span>messages a second</span>
      </p>
      <svg class="raw-spark" viewBox="0 0 59 20" preserveAspectRatio="none" aria-hidden="true">
        <polyline :points="spark" />
      </svg>
      <button type="button" class="raw-toggle" :aria-pressed="selectedOnly" :disabled="!selected"
        @click="toggleSelectedOnly">
        Selected only
      </button>
      <button type="button" class="raw-toggle pause" :aria-pressed="paused"
        @click="paused ? jump() : (paused = true)">
        {{ paused ? '▶ Resume' : '❚❚ Pause' }}
      </button>
    </div>
    <div class="raw-kinds" role="group" aria-label="Show one kind of message, counted over the last minute">
      <button type="button" :aria-pressed="!kind" @click="setKind('')">
        <span>All</span><small>kinds</small>
      </button>
      <button v-for="[key, name] in KINDS" :key="key" type="button" :class="`k-${key}`"
        :aria-pressed="kind === key" @click="setKind(key)">
        <span>{{ name }}</span><small>{{ countOf(status.counts, key) }}</small>
        <svg viewBox="0 0 100 4" preserveAspectRatio="none" aria-hidden="true">
          <rect width="100" height="4" class="track" />
          <rect :width="shares[key] * 100" height="4" />
        </svg>
      </button>
    </div>

    <div class="raw-body">
      <div ref="list" class="raw-list" tabindex="0" aria-label="Messages, newest first"
        @scroll.passive="onScroll">
        <div ref="space" class="raw-space" :style="{ height: `${shown.length * rowPx}px` }"
          @click="tap" @pointercancel="pressed = undefined" @keydown="pressed = undefined">
          <button v-for="{ message, top } in rows" :key="message.n" type="button" class="raw-row"
            :class="[`k-${kindKey(message.kind)}`, { emergency: isEmergency(message), mine: message.icao && message.icao === selected }]"
            :style="{ transform: `translateY(${top}px)` }" :data-n="message.n"
            @pointerdown="pressed = message">
            <span class="raw-time">{{ timeText(message.t) }}</span>
            <span class="raw-chip">{{ kindName(message.kind) }}</span>
            <span class="raw-who">{{ senderName(message, callsigns) }}</span>
            <span class="raw-text" :title="message.text">{{ message.text }}</span>
            <span class="raw-signal" :class="`bars-${signalBars(message.rssi)}`"
              :title="`Signal ${message.rssi} dBFS`"><i></i><i></i><i></i><i></i></span>
            <HexParts :hex="message.hex" :df="message.df" />
          </button>
        </div>
      </div>
      <div v-if="quiet" class="raw-quiet" role="status">
        <p><strong>{{ quiet[0] }}</strong></p>
        <p>{{ quiet[1] }}</p>
      </div>
      <p v-if="notice && shown.length" class="raw-strip" role="status">{{ notice[0] }}</p>
      <p v-else-if="status.dropped" class="raw-strip">
        {{ status.dropped }} messages skipped to keep up.
      </p>
      <button v-if="arrived || scrolled" type="button" class="raw-jump" @click="jump">
        ↑ {{ arrived ? `${arrived} new, jump to top` : 'Jump to top' }}
      </button>
    </div>
    <p class="raw-foot">Messages the decoder accepted, not everything received. Nothing is stored.</p>

    <div v-if="open" class="raw-detail" role="dialog" aria-label="Message breakdown">
      <header :class="[`k-${kindKey(open.kind)}`, { emergency: isEmergency(open) }]">
        <span class="raw-chip">{{ kindName(open.kind) }}</span>
        <strong>{{ senderName(open, callsigns) }}</strong>
        <button type="button" class="raw-close" aria-label="Close breakdown" @click="open = undefined">✕</button>
      </header>
      <div class="raw-detail-body">
        <p class="raw-meaning">{{ open.text }}</p>
        <p class="muted">
          {{ timeText(open.t) }}<template v-if="Number.isFinite(open.rssi)">, {{ strength(open.rssi) }} signal ({{ open.rssi }} dBFS)</template>
        </p>
        <HexParts :hex="open.hex" :df="open.df" />
        <ul class="raw-legend">
          <li v-for="[part, name] in legend" :key="part" :class="`hex-${part}`">{{ name }}</li>
        </ul>
        <dl>
          <div v-for="field in open.fields" :key="field.bits[0]">
            <dt>{{ field.name }} <small>{{ bitsText(field.bits) }}</small></dt>
            <dd><code>{{ field.value }}</code><span v-if="field.text">{{ field.text }}</span></dd>
          </div>
        </dl>
      </div>
    </div>
  </div>
</template>
