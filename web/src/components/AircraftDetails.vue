<script setup>
import { computed } from 'vue';
import { colorOf } from '../colors.js';
import {
  bearingDeg, distanceNm, emergencyMeaning, formatAltitude, formatDegrees, formatDistance,
  formatPosition, formatSeen, formatSignal, formatSpeed, formatText, formatVertRate, label,
} from '../lib.js';
import AircraftLookup from './AircraftLookup.vue';
import { sourceOf } from '../online.js';

const props = defineProps({
  colors: { type: Map, required: true },
  item: { type: Object, required: true },
  receiver: { type: Object, default: undefined },
  status: { type: String, default: '' },
  // Only where closing leads somewhere: the phone goes back to the list.
  closable: { type: Boolean, default: false },
  // The online service, whose name is given.
  source: { type: Object, default: () => sourceOf() },
});
defineEmits(['close']);

const tiles = computed(() => [
  ['Altitude', formatAltitude(props.item)],
  ['Ground speed', formatSpeed(props.item.speed)],
  ['Distance', formatDistance(distanceNm(props.receiver, props.item))],
  ['Vertical rate', formatVertRate(props.item.vert_rate)],
]);
const fields = computed(() => [
  ['Callsign', formatText(props.item.flight)],
  ['Hex', props.item.hex],
  ['Squawk', formatText(props.item.squawk)],
  ['Track', formatDegrees(props.item.track)],
  ['Bearing', formatDegrees(bearingDeg(props.receiver, props.item))],
  ['Position', formatPosition(props.item)],
  // Neither is known of an aircraft that the antenna does not hear.
  ...(props.item.online ? [] : [
    ['Signal', formatSignal(props.item.rssi)],
    ['Messages', formatText(props.item.messages)],
  ]),
  ['Last seen', formatSeen(props.item.seen)],
]);
</script>

<template>
  <section class="details" :class="{ emergency: item.emergency, online: item.online }"
    :style="{ '--c': colorOf(colors, item) }" :aria-label="`Details of ${label(item)}`">
    <div class="details-head">
      <h2>{{ label(item) }}</h2>
      <button v-if="closable" type="button" aria-label="Close details" @click="$emit('close')">✕</button>
    </div>
    <p v-if="item.emergency" class="details-alert">
      Squawk {{ formatText(item.squawk) }}: {{ emergencyMeaning(item) || item.emergency }}
    </p>
    <p v-if="status" class="details-status" role="status">{{ status }}</p>
    <p v-if="item.online" class="details-source">From {{ source.name }}, not received by your antenna</p>
    <div class="details-body">
      <AircraftLookup :item="item" :stored="item.online ? item : undefined" />
      <div>
        <dl class="tiles">
          <div v-for="[name, value] in tiles" :key="name">
            <dt>{{ name }}</dt>
            <dd>{{ value }}</dd>
          </div>
        </dl>
        <dl class="fields">
          <template v-for="[name, value] in fields" :key="name">
            <dt>{{ name }}</dt>
            <dd>{{ value }}</dd>
          </template>
        </dl>
      </div>
    </div>
  </section>
</template>
