<script setup>
import { computed, inject, ref } from 'vue';
import { colorOf } from '../colors.js';
import { useKeepFocus } from '../composables/useKeepFocus.js';
import {
  distanceNm, formatAltitude, formatDistance, formatSeen, formatSpeed, formatText, label,
} from '../lib.js';

const props = defineProps({
  colors: { type: Map, required: true },
  aircraft: { type: Array, required: true },
  receiver: { type: Object, default: undefined },
  sort: { type: Object, required: true },
  selected: { type: String, default: undefined },
  // Distance to the closest paired aircraft, by hex.
  near: { type: Map, required: true },
  // Those only known online, sorted likewise.
  online: { type: Array, default: () => [] },
});
defineEmits(['select', 'sort']);

const COLUMNS = [
  ['callsign', 'Flight / hex'], ['altitude', 'Altitude'], ['speed', 'Speed'],
  ['distance', 'Distance'], ['squawk', 'Squawk'], ['seen', 'Seen'],
];

// Own aircraft first, then the others under a heading of their own.
const rows = computed(() => (props.online.length
  ? [...props.aircraft, { heading: `Online (${props.online.length})` }, ...props.online]
  : props.aircraft));

const body = ref();
useKeepFocus(body);

const ariaSort = (sort, key) => {
  if (sort.key !== key) return 'none';
  return sort.direction > 0 ? 'ascending' : 'descending';
};
const replaying = inject('replaying', ref(false));
</script>

<template>
  <table>
    <thead>
      <tr>
        <th v-for="[key, name] in COLUMNS" :key="key" :aria-sort="ariaSort(sort, key)">
          <button type="button" @click="$emit('sort', key)">{{ name }}</button>
        </th>
      </tr>
    </thead>
    <tbody ref="body">
      <template v-for="item in rows" :key="item.hex || 'online'">
        <tr v-if="item.heading" class="list-heading">
          <th colspan="6" scope="colgroup">{{ item.heading }}</th>
        </tr>
        <tr v-else tabindex="0" :data-hex="item.hex"
          :class="{ emergency: item.emergency, online: item.online }"
          :aria-selected="item.hex === selected" :style="{ '--c': colorOf(colors, item) }"
          @click="$emit('select', item.hex)"
          @keydown.enter.prevent="$emit('select', item.hex)"
          @keydown.space.prevent="$emit('select', item.hex)">
          <td><span class="swatch" aria-hidden="true"></span>{{ label(item) }}<span
            v-if="item.online" class="online-mark">online</span><span
            v-if="near.has(item.hex)" class="near-mark">close {{ formatDistance(near.get(item.hex)) }}</span></td>
          <td>{{ formatAltitude(item) }}</td>
          <td>{{ formatSpeed(item.speed) }}</td>
          <td>{{ formatDistance(distanceNm(receiver, item)) }}</td>
          <td>{{ formatText(item.squawk) }}</td>
          <td>{{ formatSeen(item.seen) }}</td>
        </tr>
      </template>
    </tbody>
  </table>
  <p v-if="!aircraft.length" class="empty muted">{{ replaying ? 'No aircraft at this time.' : 'No aircraft received right now.' }}</p>
</template>
