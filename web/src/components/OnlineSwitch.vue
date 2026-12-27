<script setup>
import { inject, ref } from 'vue';
import { sourceLine } from '../online.js';
import { ONLINE_AREA } from '../prefs.js';

defineProps({
  on: { type: Boolean, required: true },
  // Why there are no online aircraft, if something is in the way.
  note: { type: String, default: '' },
  // The calls left, shown while nothing is in the way. It changes with every answer, so
  // unlike the note it is not announced.
  quota: { type: String, default: '' },
  // The service's name.
  source: { type: String, default: '' },
  area: { type: Number, required: true },
  // Left out where no aircraft are shown.
  slider: { type: Boolean, default: true },
  // The slider is being dragged.
  held: { type: Boolean, default: false },
});
defineEmits(['change', 'update:area', 'slide']);
const replaying = inject('replaying', ref(false));
</script>

<template>
  <div>
    <p v-if="replaying" class="replay-off">Online aircraft are off during replay.</p>
    <label class="panel-row online-row">
      <span>Online aircraft</span>
      <input type="checkbox" role="switch" class="switch" aria-label="Online aircraft"
        :checked="on" :aria-checked="on" @change="$emit('change', $event.target.checked)">
      <small v-if="on">{{ sourceLine(source) }}</small>
      <small v-if="on && note" role="status">{{ note }}</small>
      <small v-else-if="on && quota" class="quota">{{ quota }}</small>
    </label>
    <label v-if="on && slider && !replaying" class="panel-row stacked area-row" :class="{ held }">
      <span>Online area {{ area }} nm</span>
      <input type="range" :min="ONLINE_AREA.min" :max="ONLINE_AREA.max" :step="ONLINE_AREA.step"
        :value="area" @input="$emit('update:area', Number($event.target.value))"
        @pointerdown="$emit('slide', true)" @pointerup="$emit('slide', false)"
        @pointercancel="$emit('slide', false)" @change="$emit('slide', false)">
    </label>
  </div>
</template>
