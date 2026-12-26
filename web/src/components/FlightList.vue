<script setup>
import {
  computed, inject, nextTick, onBeforeUnmount, onMounted, ref, watch,
} from 'vue';
import { colorOf } from '../colors.js';
import {
  emergencyText, filterCount, filterError, formatAltitudes, formatDistances, formatDuration,
  formatWhen, isFiltered, RANGES,
} from '../flights.js';
import { receiverZone } from '../composables/receiverZone.js';
import ZoneNote from './ZoneNote.vue';
import { label } from '../lib.js';

const flights = inject('flights');
const open = ref(filterCount(flights.filters) > 0);
const more = ref();
const invalid = computed(() => filterError(flights.filters));
const count = computed(() => filterCount(flights.filters));
const filtered = computed(() => isFiltered(flights.filters));
let observer;

// The next page loads as its button scrolls into view; after an error only a tap retries.
async function watchMore() {
  observer.disconnect();
  await nextTick();
  if (more.value) observer.observe(more.value);
}

onMounted(() => {
  observer = new IntersectionObserver(([entry]) => {
    if (entry.isIntersecting && !flights.loading && !flights.error && flights.next) {
      flights.load(true);
    }
  });
  flights.show();
  watchMore();
});
onBeforeUnmount(() => observer.disconnect());
watch(() => flights.items, watchMore);

// What the title does not already say.
const subtitle = (flight) => {
  const name = label(flight);
  return [flight.registration, flight.type, flight.hex]
    .filter((value) => value && value !== name).join(' · ');
};
</script>

<template>
  <div class="flights">
    <form class="flight-filters" @submit.prevent="$event.target.querySelector('input').blur()">
      <input v-model="flights.filters.q" type="search" maxlength="32" enterkeyhint="search"
        autocapitalize="characters" autocomplete="off" autocorrect="off" spellcheck="false"
        placeholder="Callsign, registration or hex" aria-label="Search flights">
      <div class="chips" role="group" aria-label="Period">
        <button v-for="[value, name] in RANGES" :key="value" type="button"
          :aria-pressed="flights.filters.range === value"
          @click="flights.filters.range = value">{{ name }}</button>
      </div>
      <div v-if="flights.filters.range === 'custom'" class="filter-grid">
        <label>From <input v-model="flights.filters.from" type="date"></label>
        <label>To <input v-model="flights.filters.to" type="date"></label>
      </div>
      <div class="filter-actions">
        <button type="button" :aria-expanded="open" @click="open = !open">
          Filters{{ count ? ` (${count})` : '' }} <span aria-hidden="true">{{ open ? '▾' : '▸' }}</span>
        </button>
        <button type="button" :disabled="!filtered" @click="flights.clear()">Clear</button>
        <button type="button" :disabled="flights.loading" @click="flights.load()">Refresh</button>
      </div>
      <div v-if="open" class="filter-grid">
        <label>Altitude from, ft
          <input v-model="flights.filters.minAlt" type="number" inputmode="numeric" step="any">
        </label>
        <label>Altitude to, ft
          <input v-model="flights.filters.maxAlt" type="number" inputmode="numeric" step="any">
        </label>
        <label>Reached at least, nm
          <input v-model="flights.filters.minNm" type="number" inputmode="decimal" min="0" step="any">
        </label>
        <button type="button" class="toggle" :aria-pressed="flights.filters.emergency"
          @click="flights.filters.emergency = !flights.filters.emergency">Emergencies only</button>
      </div>
    </form>

    <p v-if="!flights.recording" class="not-recording" role="status">
      Not recording: new flights are not being saved right now.
    </p>
    <p v-if="invalid" class="error" role="alert">{{ invalid }}</p>
    <template v-else>
      <ZoneNote v-if="flights.items.length" />
      <ul class="flight-list">
        <li v-for="flight in flights.items" :key="flight.id">
          <button type="button" class="card flight-card" :class="{ emergency: flight.emergency }"
            :aria-current="flights.past?.id === flight.id || undefined"
            :style="{ '--c': colorOf(undefined, flight) }" @click="flights.open(flight.id, flight)">
            <span class="card-title">{{ label(flight) }}</span>
            <span class="card-distance">{{ formatWhen(flight.first, undefined, undefined, receiverZone) }}</span>
            <span v-if="subtitle(flight)" class="card-facts">{{ subtitle(flight) }}</span>
            <span class="card-facts">
              <span v-if="flight.emergency" class="flight-alert">
                Emergency: {{ emergencyText(flight) }}
              </span>
              <span>{{ formatDuration(flight) }}</span>
              <span>{{ formatAltitudes(flight) }}</span>
              <span>{{ formatDistances(flight) }}</span>
              <span v-if="!flight.points">no position</span>
            </span>
          </button>
        </li>
      </ul>
      <p v-if="flights.loading" class="muted empty" role="status">
        {{ flights.items.length ? 'Loading…' : 'Searching…' }}
      </p>
      <div v-if="flights.error" class="empty">
        <p class="error" role="alert">{{ flights.error }}</p>
        <button type="button" class="primary" @click="flights.reload()">Try again</button>
      </div>
      <p v-else-if="flights.loaded && !flights.items.length && !flights.loading" class="muted empty">
        {{ filtered ? 'No flights match these filters.' : 'No flights recorded yet.' }}
      </p>
      <button v-if="flights.next && !flights.loading && !flights.error" ref="more" type="button"
        class="load-more" @click="flights.load(true)">Load more</button>
    </template>
  </div>
</template>
