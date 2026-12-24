<script setup>
import { computed } from 'vue';
import { splitHex } from '../raw/format.js';

const props = defineProps({
  hex: { type: String, required: true },
  df: { type: Number, required: true },
});
const parts = computed(() => splitHex(props.hex, props.df));
</script>

<template>
  <code class="raw-hex"><span v-for="part in parts" :key="part.part" :class="`hex-${part.part}`">{{ part.text }}</span></code>
</template>
