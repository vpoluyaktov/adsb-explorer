<script setup>
import { ref } from 'vue';
import { filterActive, LAYERS, LINE_MINUTES, parseBound } from '../radar/features.js';
import { RANGE } from '../radar/projection.js';

const props = defineProps({
  range: { type: Number, required: true },
  layers: { type: Object, required: true },
  filter: { type: Object, required: true },
  line: { type: Number, required: true },
  inset: { type: Number, default: 0 },
});
const emit = defineEmits(['zoom', 'update:layers', 'update:filter', 'update:line']);

// The open menu: 'layers', 'filter' or none.
const open = ref('');
const toggle = (name) => { open.value = open.value === name ? '' : name; };
const setBound = (name, value) => emit('update:filter', { ...props.filter, [name]: parseBound(value) });
const nextLine = () => emit('update:line',
  LINE_MINUTES[(LINE_MINUTES.indexOf(props.line) + 1) % LINE_MINUTES.length]);
</script>

<template>
  <div class="radar-controls" :style="{ '--inset': `${inset}px` }" @keydown.escape="open = ''">
    <div v-if="open === 'layers'" class="radar-menu radar-layers" role="group" aria-label="Map layers">
      <button v-for="[key, name] in LAYERS" :key="key" type="button" role="switch"
        :aria-checked="layers[key]" @click="emit('update:layers', { ...layers, [key]: !layers[key] })">
        <span>{{ name }}</span><span aria-hidden="true">{{ layers[key] ? 'ON' : 'OFF' }}</span>
      </button>
    </div>
    <form v-if="open === 'filter'" class="radar-menu radar-bounds" @submit.prevent="open = ''">
      <p>Altitude, hundreds of feet</p>
      <label>Low <input type="number" inputmode="numeric" min="0" max="999" :value="filter.low"
        @change="setBound('low', $event.target.value)"></label>
      <label>High <input type="number" inputmode="numeric" min="0" max="999" :value="filter.high"
        @change="setBound('high', $event.target.value)"></label>
      <button type="button" @click="emit('update:filter', { low: null, high: null })">Show all</button>
      <button type="submit">Done</button>
    </form>
    <div class="radar-bar">
      <div class="radar-range" role="group" aria-label="Range">
        <button type="button" aria-label="Zoom out" :disabled="range >= RANGE.max"
          @click="emit('zoom', 1 / 1.5)">−</button>
        <span role="status">{{ Math.round(range) }} nm</span>
        <button type="button" aria-label="Zoom in" :disabled="range <= RANGE.min"
          @click="emit('zoom', 1.5)">+</button>
      </div>
      <button type="button" :aria-expanded="open === 'layers'" @click="toggle('layers')">Layers</button>
      <button type="button" :aria-expanded="open === 'filter'" :class="{ active: filterActive(filter) }"
        @click="toggle('filter')">Filter</button>
      <button type="button" aria-label="Direction line" @click="nextLine">
        Line {{ line ? `${line}m` : 'off' }}
      </button>
    </div>
  </div>
</template>
