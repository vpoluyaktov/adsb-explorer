<script setup>
import { computed } from 'vue';
import { formatWhen } from '../flights.js';
import { receiverZone } from '../composables/receiverZone.js';
import { label } from '../lib.js';

const props = defineProps({ past: { type: Object, required: true } });
defineEmits(['retry', 'close']);

const note = computed(() => {
  const { loading, error, drawing } = props.past;
  if (error) return error;
  if (loading) return 'Loading the track…';
  return drawing.points.length ? '' : 'No position was received, so there is no track.';
});
</script>

<template>
  <div class="past-bar">
    <p role="status">
      <strong>Past flight<template v-if="past.flight">, {{ formatWhen(past.flight.first, undefined, undefined, receiverZone) }}</template></strong>
      <span v-if="note">{{ note }}</span>
      <span v-else>{{ label(past.flight) }} · live aircraft are hidden</span>
    </p>
    <button v-if="past.error" type="button" @click="$emit('retry')">Retry</button>
    <button type="button" class="back" @click="$emit('close')">Back to live</button>
  </div>
</template>
