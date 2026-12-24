<script setup>
import { LAYERS } from '../radar/features.js';

defineProps({
  layers: { type: Object, required: true },
});
defineEmits(['update:layers']);
</script>

<template>
  <div role="group" aria-label="Map layers">
    <button v-for="[key, name] in LAYERS" :key="key" type="button" role="switch"
      :aria-checked="layers[key]" @click="$emit('update:layers', { ...layers, [key]: !layers[key] })">
      <span>{{ name }}</span><span aria-hidden="true">{{ layers[key] ? 'ON' : 'OFF' }}</span>
    </button>
  </div>
</template>
