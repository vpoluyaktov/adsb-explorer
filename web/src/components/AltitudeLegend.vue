<script setup>
import { BANDS, EMERGENCY_COLOR, GROUND_COLOR, UNKNOWN_COLOR } from '../altitude.js';

const ENTRIES = [
  { color: GROUND_COLOR, label: 'gnd' },
  ...BANDS,
  { color: UNKNOWN_COLOR, label: '?' },
  { color: EMERGENCY_COLOR, label: 'SOS' },
];
</script>

<template>
  <ul class="legend" aria-label="Colour by altitude in feet; red is an emergency">
    <li v-for="entry in ENTRIES" :key="entry.label" :style="{ '--c': entry.color }">
      {{ entry.label }}
    </li>
  </ul>
</template>
