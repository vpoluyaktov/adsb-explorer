<script setup>
import { ref } from 'vue';
import { colorOf } from '../colors.js';
import { useKeepFocus } from '../composables/useKeepFocus.js';
import {
  climb, distanceNm, formatAltitude, formatDistance, formatSeen, formatSpeed, formatText, label,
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

const CHIPS = [
  ['distance', 'Distance'], ['altitude', 'Altitude'], ['speed', 'Speed'],
  ['callsign', 'Callsign'], ['squawk', 'Squawk'], ['seen', 'Seen'],
];

const list = ref();
useKeepFocus(list);
</script>

<template>
  <div>
    <div class="chips" role="group" aria-label="Sort aircraft">
      <button v-for="[key, name] in CHIPS" :key="key" type="button"
        :aria-pressed="sort.key === key" @click="$emit('sort', key)">
        {{ name }}
        <span v-if="sort.key === key" :aria-label="sort.direction > 0 ? 'ascending' : 'descending'">
          {{ sort.direction > 0 ? '▲' : '▼' }}
        </span>
      </button>
    </div>
    <ul ref="list" class="cards">
      <li v-for="item in aircraft" :key="item.hex">
        <button type="button" class="card" :data-hex="item.hex"
          :class="{ emergency: item.emergency }" :aria-pressed="item.hex === selected"
          :style="{ '--c': colorOf(colors, item) }" @click="$emit('select', item.hex)">
          <span class="card-head">
            <span class="card-title">{{ label(item) }}</span>
            <span v-if="near.has(item.hex)" class="near-mark">close {{ formatDistance(near.get(item.hex)) }}</span>
          </span>
          <span class="card-distance">{{ formatDistance(distanceNm(receiver, item)) }}</span>
          <span class="card-facts one-line">
            <span class="badge">{{ formatAltitude(item) }}</span>
            <span v-if="climb(item)" class="card-climb">
              <span aria-hidden="true">{{ climb(item).text }}</span>
              <span class="visually-hidden">{{ climb(item).spoken }}</span>
            </span>
            <span>{{ formatSpeed(item.speed) }}</span>
            <span>sq {{ formatText(item.squawk) }}</span>
            <span class="card-seen">{{ formatSeen(item.seen) }}</span>
          </span>
        </button>
      </li>
    </ul>
    <p v-if="!aircraft.length" class="empty muted">No aircraft received right now.</p>
  </div>
</template>
