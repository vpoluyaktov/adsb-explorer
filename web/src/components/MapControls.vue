<script setup>
import { defineAsyncComponent, provide, ref } from 'vue';
import { loadPart } from '../lazy.js';
import {
  CURTAINS, EXAGGERATION, MODES, ONLINE_AREA,
} from '../prefs.js';
import { sourceLine } from '../online.js';
import LoadFailed from './LoadFailed.vue';

const MODE_NAMES = {
  '2d': '2D', '3d': '3D', radar: 'Radar', raw: 'Raw',
};

defineProps({
  mode: { type: String, required: true },
  exaggeration: { type: Number, required: true },
  inset: { type: Number, default: 0 },
  // Leaves out the slider where the map is short.
  compact: { type: Boolean, default: false },
  curtain: { type: String, required: true },
  // Narrow screens have the curtain switch above the slider rather than in the button row.
  phone: { type: Boolean, default: false },
  tiles: { type: Boolean, required: true },
  // Undefined where there is no online source.
  online: { type: Boolean, default: undefined },
  onlineNote: { type: String, default: '' },
  onlineQuota: { type: String, default: '' },
  onlineSource: { type: String, default: '' },
  onlineArea: { type: Number, required: true },
});
defineEmits(['update:mode', 'update:exaggeration', 'update:tiles', 'update:curtain',
  'update:online', 'reset', 'update:onlineArea']);
const proximity = ref(false);
// Loaded when first opened.
const ProximitySettings = defineAsyncComponent({
  loader: () => loadPart('proximity', () => import('./ProximitySettings.vue')),
  errorComponent: LoadFailed,
});
provide('lazyScreen', { part: 'proximity', close: () => { proximity.value = false; } });
</script>

<template>
  <div class="map-controls" :style="{ '--inset': `${inset}px` }">
    <div v-if="mode === '3d' && !compact" class="slider-stack">
      <div v-if="phone" class="mode-switch curtain-switch" role="group"
        aria-label="Curtain">
        <span aria-hidden="true">Curtain</span>
        <button v-for="name in CURTAINS" :key="name" type="button"
          :aria-pressed="curtain === name" @click="$emit('update:curtain', name)">
          {{ name[0].toUpperCase() + name.slice(1) }}
        </button>
      </div>
      <label class="exaggeration">
        <span>height ×{{ exaggeration }}</span>
        <input type="range" :min="EXAGGERATION.min" :max="EXAGGERATION.max" step="1"
          :value="exaggeration" @input="$emit('update:exaggeration', Number($event.target.value))">
      </label>
    </div>
    <div class="mode-stack" :class="{ noted: online && mode !== 'raw' }">
      <div v-if="mode === '3d' && !phone" class="mode-switch curtain-switch" role="group"
        aria-label="Curtain">
        <span aria-hidden="true">Curtain</span>
        <button v-for="name in CURTAINS" :key="name" type="button"
          :aria-pressed="curtain === name" @click="$emit('update:curtain', name)">
          {{ name[0].toUpperCase() + name.slice(1) }}
        </button>
      </div>
      <div class="button-row">
        <button v-if="mode !== 'raw'" type="button" class="map-button" @click="$emit('reset')">
          Reset view
        </button>
        <button v-if="mode === '2d' || mode === '3d'" type="button" class="map-button" :aria-pressed="tiles" aria-label="Street map"
          @click="$emit('update:tiles', !tiles)">
          Map
        </button>
        <span v-if="online !== undefined && mode !== 'raw'" class="online-switch">
          <button type="button" class="map-button wide" :aria-pressed="online"
            aria-label="Online aircraft" @click="$emit('update:online', !online)">
            Online
          </button>
          <span v-if="online" class="online-below">
            <label class="exaggeration">
              <span>area {{ onlineArea }} nm</span>
              <input type="range" :min="ONLINE_AREA.min" :max="ONLINE_AREA.max"
                :step="ONLINE_AREA.step" :value="onlineArea" aria-label="Online area"
                @input="$emit('update:onlineArea', Number($event.target.value))">
            </label>
            <small class="online-note">{{ sourceLine(onlineSource) }}</small>
            <small v-if="onlineNote" class="online-note" role="status">{{ onlineNote }}</small>
            <small v-else-if="onlineQuota" class="online-note">{{ onlineQuota }}</small>
          </span>
        </span>
        <button v-if="mode !== 'raw'" type="button" class="map-button wide" aria-haspopup="dialog"
          @click="proximity = true">
          Proximity
        </button>
        <div class="mode-switch" role="group" aria-label="Map mode">
          <button v-for="name in MODES" :key="name" type="button" :class="{ word: name === 'radar' || name === 'raw' }"
            :aria-pressed="mode === name" @click="$emit('update:mode', name)">
            {{ MODE_NAMES[name] }}
          </button>
        </div>
      </div>
    </div>
    <ProximitySettings v-if="proximity" @close="proximity = false" />
  </div>
</template>
