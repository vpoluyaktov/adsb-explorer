<script setup>
import { inject, ref } from 'vue';
import { DISTANCES_NM, HEIGHTS_FT } from '../proximity.js';

defineProps({
  // In the phone panel the limits show only while the warnings are on.
  compact: { type: Boolean, default: false },
});
const { settings, set } = inject('proximity');
const replaying = inject('replaying', ref(false));
</script>

<template>
  <p v-if="replaying" class="replay-off">Proximity warnings are off during replay.</p>
  <label class="near-switch">
    <template v-if="compact">
      <span>Proximity warnings</span>
      <input type="checkbox" role="switch" class="switch" :checked="settings.on"
        :aria-checked="settings.on" @change="set({ on: $event.target.checked })">
    </template>
    <template v-else>
      <input type="checkbox" :checked="settings.on" @change="set({ on: $event.target.checked })">
      Warn when aircraft are close to each other
    </template>
  </label>
  <template v-if="!compact || settings.on">
    <label>
      Distance under
      <select :value="settings.nm" :disabled="!settings.on"
        @change="set({ nm: Number($event.target.value) })">
        <option v-for="nm in DISTANCES_NM" :key="nm" :value="nm">{{ nm }} nm</option>
      </select>
    </label>
    <label>
      Height difference under
      <select :value="settings.feet" :disabled="!settings.on"
        @change="set({ feet: Number($event.target.value) })">
        <option v-for="feet in HEIGHTS_FT" :key="feet" :value="feet">{{ feet }} ft</option>
      </select>
    </label>
  </template>
</template>
