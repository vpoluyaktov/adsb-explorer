<script setup>
import { inject, onMounted, ref } from 'vue';
import ProximityFields from './ProximityFields.vue';

defineEmits(['close']);
const { settings } = inject('proximity');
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
      <ProximityFields />
      <p>Two aircraft in the air are marked when they are less than {{ settings.nm }} nm apart over
        the ground and less than {{ settings.feet }} ft above or below each other.</p>
      <p class="muted">Planes are often this close on purpose, for example on approach or when they
        see each other, and the receiver does not hear everything.</p>
      <p class="muted">Remembered on this device.</p>
    </form>
  </dialog>
</template>
