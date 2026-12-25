<script setup>
import { computed } from 'vue';
import { receiverZone } from '../composables/receiverZone.js';
import { zoneNote } from '../zone.js';

// Comes with the data it is about, so that nothing already shown moves.
const note = computed(() => zoneNote(receiverZone.value));
</script>

<template>
  <p v-if="note" class="zone-note muted">{{ note }}</p>
</template>
