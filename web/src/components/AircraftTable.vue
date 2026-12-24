<script setup>
import { ref } from 'vue';
import { colorOf } from '../colors.js';
import { useKeepFocus } from '../composables/useKeepFocus.js';
import {
  distanceNm, formatAltitude, formatDistance, formatSeen, formatSpeed, formatText, label,
} from '../lib.js';

defineProps({
  colors: { type: Map, required: true },
  aircraft: { type: Array, required: true },
  receiver: { type: Object, default: undefined },
  sort: { type: Object, required: true },
  selected: { type: String, default: undefined },
  // Distance to the closest paired aircraft, by hex.
  near: { type: Map, required: true },
});
defineEmits(['select', 'sort']);

const COLUMNS = [
  ['callsign', 'Flight / hex'], ['altitude', 'Altitude'], ['speed', 'Speed'],
  ['distance', 'Distance'], ['squawk', 'Squawk'], ['seen', 'Seen'],
];

const body = ref();
useKeepFocus(body);

const ariaSort = (sort, key) => {
  if (sort.key !== key) return 'none';
  return sort.direction > 0 ? 'ascending' : 'descending';
};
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
      <tr v-for="item in aircraft" :key="item.hex" tabindex="0" :data-hex="item.hex"
        :class="{ emergency: item.emergency }" :aria-selected="item.hex === selected"
        :style="{ '--c': colorOf(colors, item) }"
        @click="$emit('select', item.hex)"
        @keydown.enter.prevent="$emit('select', item.hex)"
        @keydown.space.prevent="$emit('select', item.hex)">
        <td><span class="swatch" aria-hidden="true"></span>{{ label(item) }}<span
          v-if="near.has(item.hex)" class="near-mark">close {{ formatDistance(near.get(item.hex)) }}</span></td>
        <td>{{ formatAltitude(item) }}</td>
        <td>{{ formatSpeed(item.speed) }}</td>
        <td>{{ formatDistance(distanceNm(receiver, item)) }}</td>
        <td>{{ formatText(item.squawk) }}</td>
        <td>{{ formatSeen(item.seen) }}</td>
      </tr>
    </tbody>
  </table>
  <p v-if="!aircraft.length" class="empty muted">No aircraft received right now.</p>
</template>
