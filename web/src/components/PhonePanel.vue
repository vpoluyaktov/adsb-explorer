<script setup>
import { computed, ref } from 'vue';
import OnlineSwitch from './OnlineSwitch.vue';
import { SETTINGS_ROWS } from '../phone.js';
import { CURTAINS, EXAGGERATION } from '../prefs.js';
import { filterActive, filterText, LINE_MINUTES } from '../radar/features.js';
import { RANGE } from '../radar/projection.js';
import ProximityFields from './ProximityFields.vue';
import RadarBounds from './RadarBounds.vue';
import RadarLayers from './RadarLayers.vue';

const props = defineProps({
  mode: { type: String, required: true },
  // A longer group shown in place of the rows: 'layers', 'filter' or none.
  page: { type: String, default: '' },
  tiles: { type: Boolean, required: true },
  curtain: { type: String, required: true },
  exaggeration: { type: Number, required: true },
  range: { type: Number, required: true },
  layers: { type: Object, required: true },
  filter: { type: Object, required: true },
  line: { type: Number, required: true },
  // Undefined where there is no online source.
  online: { type: Boolean, default: undefined },
  onlineNote: { type: String, default: '' },
  onlineQuota: { type: String, default: '' },
  onlineSource: { type: String, default: '' },
  onlineArea: { type: Number, required: true },
});
defineEmits(['page', 'legend', 'zoom', 'update:tiles', 'update:curtain',
  'update:exaggeration', 'update:layers', 'update:filter', 'update:line', 'update:online',
  'update:onlineArea',
  'replay']);

const TITLES = { layers: 'Layers', filter: 'Altitude filter' };
const rows = computed(() => SETTINGS_ROWS[props.mode]);
// While a slider is held, only it stays, so that the map behind shows its effect.
const sliding = ref('');
</script>

<template>
  <div class="phone-panel" role="dialog" :class="{ sliding }"
    :aria-label="TITLES[page] || 'Settings'">
    <template v-if="page">
      <button type="button" class="panel-back" @click="$emit('page', '')">
        <span aria-hidden="true">‹</span> {{ TITLES[page] }}
      </button>
      <RadarLayers v-if="page === 'layers'" class="radar-layers" :layers="layers"
        @update:layers="$emit('update:layers', $event)" />
      <RadarBounds v-else class="radar-bounds" :filter="filter"
        @update:filter="$emit('update:filter', $event)" @done="$emit('page', '')" />
    </template>
    <template v-else>
      <OnlineSwitch v-if="online !== undefined" :on="online" :note="onlineNote" :quota="onlineQuota" :source="onlineSource"
        :area="onlineArea" :slider="mode !== 'raw'" :held="sliding === 'area'"
        @change="$emit('update:online', $event)" @update:area="$emit('update:onlineArea', $event)"
        @slide="sliding = $event ? 'area' : ''" />
      <template v-for="row in rows" :key="row">
        <label v-if="row === 'street'" class="panel-row">
          <span>Street map</span>
          <input type="checkbox" role="switch" class="switch" :checked="tiles" :aria-checked="tiles"
            @change="$emit('update:tiles', $event.target.checked)">
        </label>
        <div v-else-if="row === 'curtain'" class="panel-row stacked" role="radiogroup"
          aria-label="Curtain">
          <span aria-hidden="true">Curtain</span>
          <div class="segments">
            <button v-for="name in CURTAINS" :key="name" type="button" role="radio"
              :aria-checked="curtain === name" @click="$emit('update:curtain', name)">
              {{ name[0].toUpperCase() + name.slice(1) }}
            </button>
          </div>
        </div>
        <label v-else-if="row === 'height'" class="panel-row stacked"
          :class="{ held: sliding === 'height' }">
          <span>Height ×{{ exaggeration }}</span>
          <input type="range" :min="EXAGGERATION.min" :max="EXAGGERATION.max" step="1"
            :value="exaggeration" @input="$emit('update:exaggeration', Number($event.target.value))"
            @pointerdown="sliding = 'height'" @pointerup="sliding = ''"
            @pointercancel="sliding = ''" @change="sliding = ''">
        </label>
        <div v-else-if="row === 'range'" class="panel-row" role="group" aria-label="Range">
          <span>Range</span>
          <div class="segments">
            <button type="button" aria-label="Zoom out" :disabled="range >= RANGE.max"
              @click="$emit('zoom', 1 / 1.5)">−</button>
            <span role="status">{{ Math.round(range) }} nm</span>
            <button type="button" aria-label="Zoom in" :disabled="range <= RANGE.min"
              @click="$emit('zoom', 1.5)">+</button>
          </div>
        </div>
        <button v-else-if="row === 'layers'" type="button" class="panel-row"
          @click="$emit('page', 'layers')">
          <span>Layers</span><span aria-hidden="true">›</span>
        </button>
        <button v-else-if="row === 'filter'" type="button" class="panel-row"
          @click="$emit('page', 'filter')">
          <span>Altitude filter</span>
          <span><small v-if="filterActive(filter)">{{ filterText(filter) }}</small> ›</span>
        </button>
        <div v-else-if="row === 'line'" class="panel-row stacked" role="radiogroup"
          aria-label="Direction line">
          <span aria-hidden="true">Direction line</span>
          <div class="segments">
            <button v-for="minutes in LINE_MINUTES" :key="minutes" type="button" role="radio"
              :aria-checked="line === minutes" @click="$emit('update:line', minutes)">
              {{ minutes ? `${minutes} min` : 'Off' }}
            </button>
          </div>
        </div>
        <div v-else-if="row === 'proximity'" class="near-settings">
          <ProximityFields compact />
        </div>
        <button v-else-if="row === 'replay'" type="button" class="panel-row"
          @click="$emit('replay')">
          <span>Replay</span><span aria-hidden="true">›</span>
        </button>
        <button v-else-if="row === 'legend'" type="button" class="panel-row" @click="$emit('legend')">
          <span>Legend</span><span aria-hidden="true">›</span>
        </button>
      </template>
    </template>
  </div>
</template>
