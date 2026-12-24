<script setup>
import { useLookup } from '../composables/useLookup.js';
import { airportCode, airportPlace, typeName } from '../lookup.js';

const props = defineProps({
  item: { type: Object, required: true },
  // A past flight's recorded registration and type, shown where the lookup has none.
  stored: { type: Object, default: undefined },
});
const state = useLookup(() => props.item);

const MESSAGES = {
  unknown: 'Not in the adsbdb database.',
  unavailable: 'Aircraft details are unavailable right now.',
  disabled: 'Lookups are turned off.',
};
const ROUTE_MESSAGES = { unknown: 'Route unknown.', unavailable: 'Route unavailable right now.' };
</script>

<template>
  <div class="lookup">
    <p v-if="!state.supported" class="muted">No lookup for non-ICAO addresses.</p>
    <p v-else-if="state.loading && !state.aircraft" class="muted" role="status">
      Looking up aircraft…
    </p>
    <template v-else>
      <dl v-if="state.aircraft?.status === 'ok'" class="fields">
        <dt>Registration</dt>
        <dd>{{ state.aircraft.registration || stored?.registration || '–' }}</dd>
        <dt>Type</dt>
        <dd>{{ typeName(state.aircraft, stored?.type) }}</dd>
        <dt>Owner</dt>
        <dd>{{ state.aircraft.owner || '–' }}</dd>
      </dl>
      <p v-else class="muted">{{ MESSAGES[state.aircraft?.status] || MESSAGES.unavailable }}</p>

      <p v-if="state.loading" class="muted" role="status">Looking up route…</p>
      <div v-else-if="state.route?.status === 'ok'" class="route">
        <p class="route-codes">
          {{ airportCode(state.route.origin) }} → {{ airportCode(state.route.destination) }}
        </p>
        <p>{{ airportPlace(state.route.origin) }} → {{ airportPlace(state.route.destination) }}</p>
        <small class="muted">route from adsbdb by callsign, may be wrong</small>
      </div>
      <p v-else-if="ROUTE_MESSAGES[state.route?.status]" class="muted">
        {{ ROUTE_MESSAGES[state.route.status] }}
      </p>
    </template>
    <dl v-if="(stored?.registration || stored?.type) && !state.loading
      && state.aircraft?.status !== 'ok'" class="fields">
      <dt>Registration</dt>
      <dd>{{ stored.registration || '–' }}</dd>
      <dt>Type</dt>
      <dd>{{ stored.type || '–' }}</dd>
    </dl>
  </div>
</template>
