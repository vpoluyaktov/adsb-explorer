<script setup>
import { computed } from 'vue';
import {
  emergencyText, formatAltitudes, formatDistances, formatDuration, formatWhen,
} from '../flights.js';
import { receiverZone } from '../composables/receiverZone.js';
import { formatText, label } from '../lib.js';
import AircraftLookup from './AircraftLookup.vue';

const props = defineProps({
  // The chosen flight, as useFlights holds it.
  past: { type: Object, required: true },
});

const flight = computed(() => props.past.flight);
const tiles = computed(() => [
  ['Started', formatWhen(flight.value.first, undefined, undefined, receiverZone.value)],
  ['Ended', formatWhen(flight.value.last, undefined, undefined, receiverZone.value)],
  ['Duration', formatDuration(flight.value)],
  ['Altitude', formatAltitudes(flight.value)],
  ['Distance', formatDistances(flight.value)],
  ['Track points', String(flight.value.points)],
]);
// Registration and type are part of the lookup above.
const fields = computed(() => [
  ['Callsign', formatText(flight.value.flight)],
  ['Hex', flight.value.hex],
]);
</script>

<template>
  <section class="details flight-details" :class="{ emergency: flight?.emergency }"
    :style="{ '--c': past.drawing?.color || 'var(--accent)' }" aria-label="Past flight details">
    <template v-if="flight">
      <div class="details-head">
        <h2>{{ label(flight) }}</h2>
      </div>
      <p v-if="flight.emergency" class="details-alert">Emergency: {{ emergencyText(flight) }}</p>
      <div class="details-body">
        <dl class="tiles">
          <div v-for="[name, value] in tiles" :key="name">
            <dt>{{ name }}</dt>
            <dd>{{ value }}</dd>
          </div>
        </dl>
        <div>
          <AircraftLookup :key="flight.hex" :item="flight" :stored="flight" />
          <dl class="fields">
            <template v-for="[name, value] in fields" :key="name">
              <dt>{{ name }}</dt>
              <dd>{{ value }}</dd>
            </template>
          </dl>
        </div>
      </div>
    </template>
    <p v-else class="empty muted" role="status">{{ past.error || 'Loading the flight…' }}</p>
  </section>
</template>
