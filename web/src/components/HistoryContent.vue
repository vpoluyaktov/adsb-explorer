<script setup>
import {
  computed, inject, onBeforeUnmount, onMounted, ref,
} from 'vue';
import { fetchHistory } from '../api.js';
import { learnZone, receiverZone } from '../composables/receiverZone.js';
import { barHeights, formatDay } from '../history.js';
import { formatAltitude, formatDistance, label } from '../lib.js';
import FlightList from './FlightList.vue';
import ZoneNote from './ZoneNote.vue';

const props = defineProps({
  // How often to reload while shown; 0 loads once.
  refreshMs: { type: Number, default: 0 },
});
const emit = defineEmits(['signed-out']);

const flights = inject('flights');
const openReplay = inject('openReplay');
const TABS = [['summary', 'Summary'], ['flights', 'Flights']];
const history = ref();
const error = ref('');
// Undefined follows the latest day.
const pickedDay = ref();
let timer;

const days = computed(() => history.value?.days || []);
const heights = computed(() => barHeights(days.value));
const picked = computed(() => {
  const index = days.value.findIndex((entry) => entry.day === pickedDay.value);
  return index < 0 ? days.value.length - 1 : index;
});
const day = computed(() => days.value[picked.value]);
const farthest = computed(() => history.value?.farthest);

async function load() {
  error.value = '';
  try {
    const response = await fetchHistory();
    if (response.status === 401) {
      emit('signed-out');
      return;
    }
    if (!response.ok) throw new Error(`HTTP ${response.status}`);
    const body = await response.json();
    learnZone(body);
    history.value = body;
  } catch (err) {
    error.value = `History is unavailable: ${err.message}`;
  }
}

function pick(index) {
  pickedDay.value = index === days.value.length - 1 ? undefined : days.value[index]?.day;
}

onMounted(() => {
  load();
  if (props.refreshMs) timer = setInterval(load, props.refreshMs);
});
onBeforeUnmount(() => clearInterval(timer));
</script>

<template>
  <div class="history-content">
    <div class="chips tabs" role="group" aria-label="History view">
      <button v-for="[value, name] in TABS" :key="value" type="button"
        :aria-pressed="flights.tab === value" @click="flights.tab = value">{{ name }}</button>
    </div>
    <FlightList v-if="flights.tab === 'flights'" />
    <template v-else>
      <p v-if="history && !history.recording" class="not-recording" role="status">
        Not recording: new flights are not being saved right now.
      </p>
      <template v-if="error">
        <p class="error" role="alert">{{ error }}</p>
        <button type="button" class="primary" @click="load">Try again</button>
      </template>
      <p v-if="!history && !error" class="muted" role="status">Loading…</p>
      <template v-if="history">
        <ZoneNote />
        <div class="summary">
          <component :is="farthest?.flight_id ? 'button' : 'section'" class="record"
            :type="farthest?.flight_id ? 'button' : undefined"
            @click="farthest?.flight_id && flights.open(farthest.flight_id)">
            <h3>All-time farthest</h3>
            <template v-if="farthest">
              <p class="big">{{ formatDistance(farthest.nm) }}</p>
              <p>
                {{ label(farthest) }} · {{ formatAltitude(farthest) }} ·
                {{ new Date(farthest.time).toLocaleString(undefined, { timeZone: receiverZone }) }}
              </p>
              <p v-if="farthest.flight_id" class="record-link">Show this flight ›</p>
            </template>
            <p v-else>No contact recorded yet.</p>
          </component>

          <dl class="today">
            <div>
              <dt>Aircraft today</dt>
              <dd>{{ history.today.aircraft }}</dd>
            </div>
            <div>
              <dt>Farthest today</dt>
              <dd>{{ formatDistance(history.today.farthest_nm) }}</dd>
            </div>
          </dl>
        </div>

        <h3>Aircraft per day, last 30 recorded</h3>
        <template v-if="day">
          <div class="picker">
            <button type="button" aria-label="Previous day" :disabled="picked === 0"
              @click="pick(picked - 1)">‹</button>
            <p role="status">
              <strong>{{ formatDay(day.day) }}: {{ day.aircraft }} aircraft</strong>
              <span class="muted">farthest {{ formatDistance(day.farthest_nm) }}</span>
            </p>
            <button type="button" aria-label="Next day" :disabled="picked === days.length - 1"
              @click="pick(picked + 1)">›</button>
          </div>
          <button type="button" class="replay-day" :disabled="!day.aircraft"
            @click="openReplay(day.day)">Replay this day</button>
          <div class="chart">
            <button v-for="(entry, i) in days" :key="entry.day" type="button"
              :aria-label="`${formatDay(entry.day)}: ${entry.aircraft} aircraft`"
              :aria-pressed="i === picked" @click="pick(i)">
              <span :style="{ height: `${heights[i]}%` }"></span>
            </button>
          </div>
          <p class="axis muted">
            <span>{{ formatDay(days[0].day) }}</span>
            <span>{{ formatDay(days[days.length - 1].day) }}</span>
          </p>
        </template>
        <p v-else class="muted">No days recorded yet.</p>
      </template>
    </template>
  </div>
</template>
