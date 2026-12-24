<script setup>
import { EXAGGERATION } from '../prefs.js';

defineProps({
  mode: { type: String, required: true },
  exaggeration: { type: Number, required: true },
  inset: { type: Number, default: 0 },
  // Leaves out the slider where the map is short.
  compact: { type: Boolean, default: false },
  curtain: { type: Boolean, required: true },
  tiles: { type: Boolean, required: true },
});
defineEmits(['update:mode', 'update:exaggeration', 'update:tiles', 'update:curtain', 'reset']);
</script>

<template>
  <div class="map-controls" :style="{ '--inset': `${inset}px` }">
    <div v-if="mode === '3d' && !compact" class="slider-stack">
      <button type="button" class="map-button curtain-button" :aria-pressed="curtain"
        @click="$emit('update:curtain', !curtain)">
        Curtain
      </button>
      <label class="exaggeration">
        <span>height ×{{ exaggeration }}</span>
        <input type="range" :min="EXAGGERATION.min" :max="EXAGGERATION.max" step="1"
          :value="exaggeration" @input="$emit('update:exaggeration', Number($event.target.value))">
      </label>
    </div>
    <div class="mode-stack">
      <button type="button" class="map-button" @click="$emit('reset')">Reset view</button>
      <button type="button" class="map-button" :aria-pressed="tiles" aria-label="Street map"
        @click="$emit('update:tiles', !tiles)">
        Map
      </button>
      <div class="mode-switch" role="group" aria-label="Map mode">
        <button v-for="name in ['2d', '3d']" :key="name" type="button"
          :aria-pressed="mode === name" @click="$emit('update:mode', name)">
          {{ name.toUpperCase() }}
        </button>
      </div>
    </div>
  </div>
</template>
