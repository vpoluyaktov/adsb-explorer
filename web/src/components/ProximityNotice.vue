<script setup>
import { ref, watch } from 'vue';
import { noticeText } from '../proximity.js';

const props = defineProps({
  pairs: { type: Array, required: true },
});
defineEmits(['choose']);

// Read out once when a pair appears, not as its numbers change.
const announced = ref('');
let known = new Set();
watch(() => props.pairs, (pairs) => {
  const fresh = pairs.filter((pair) => !known.has(pair.key));
  known = new Set(pairs.map((pair) => pair.key));
  if (fresh.length) announced.value = noticeText(fresh);
  else if (!pairs.length) announced.value = '';
}, { immediate: true });
</script>

<template>
  <div>
    <p class="visually-hidden" aria-live="polite">{{ announced }}</p>
    <button v-if="pairs.length" type="button" class="near-notice" @click="$emit('choose', pairs[0])">
      {{ noticeText(pairs) }}
    </button>
  </div>
</template>
