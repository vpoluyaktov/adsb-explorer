<script setup>
import { parseBound } from '../radar/features.js';

const props = defineProps({
  filter: { type: Object, required: true },
});
const emit = defineEmits(['update:filter', 'done']);
const setBound = (name, value) => emit('update:filter', { ...props.filter, [name]: parseBound(value) });
</script>

<template>
  <form @submit.prevent="emit('done')">
    <p>Altitude, hundreds of feet</p>
    <label>Low <input type="number" inputmode="numeric" min="0" max="999" :value="filter.low"
      @change="setBound('low', $event.target.value)"></label>
    <label>High <input type="number" inputmode="numeric" min="0" max="999" :value="filter.high"
      @change="setBound('high', $event.target.value)"></label>
    <button type="button" @click="emit('update:filter', { low: null, high: null })">Show all</button>
    <button type="submit">Done</button>
  </form>
</template>
