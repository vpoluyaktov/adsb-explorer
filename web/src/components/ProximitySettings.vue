<script setup>
import { inject, onMounted, ref } from 'vue';
import { DISTANCES_NM, HEIGHTS_FT } from '../proximity.js';

defineEmits(['close']);
const { settings, set } = inject('proximity');
const dialog = ref();
onMounted(() => dialog.value.showModal());
</script>

<template>
  <dialog ref="dialog" class="screen narrow" aria-labelledby="proximity-title" @close="$emit('close')">
    <div class="screen-head">
      <h2 id="proximity-title">Proximity warnings</h2>
      <button type="button" aria-label="Close" @click="dialog.close()">✕</button>
    </div>
    <form class="near-settings" @submit.prevent>
      <label class="near-switch">
        <input type="checkbox" :checked="settings.on" @change="set({ on: $event.target.checked })">
        Warn when aircraft are close to each other
      </label>
      <label>
        Closer than
        <select :value="settings.nm" :disabled="!settings.on"
          @change="set({ nm: Number($event.target.value) })">
          <option v-for="nm in DISTANCES_NM" :key="nm" :value="nm">{{ nm }} nm</option>
        </select>
      </label>
      <label>
        Height apart under
        <select :value="settings.feet" :disabled="!settings.on"
          @change="set({ feet: Number($event.target.value) })">
          <option v-for="feet in HEIGHTS_FT" :key="feet" :value="feet">{{ feet }} ft</option>
        </select>
      </label>
      <p>Two aircraft in the air are marked when they are less than {{ settings.nm }} nm apart over
        the ground and less than {{ settings.feet }} ft above or below each other.</p>
      <p class="muted">Planes are often this close on purpose, for example on approach or when they
        see each other, and the receiver does not hear everything.</p>
      <p class="muted">Remembered on this device.</p>
    </form>
  </dialog>
</template>
