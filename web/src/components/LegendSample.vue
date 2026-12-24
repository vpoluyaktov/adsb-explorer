<script setup>
import { onMounted, ref } from 'vue';

const props = defineProps({
  // Called with the context and the size in CSS pixels.
  draw: { type: Function, required: true },
  width: { type: Number, default: 96 },
  height: { type: Number, default: 40 },
  label: { type: String, default: '' },
});
const canvas = ref();

onMounted(() => {
  const ratio = window.devicePixelRatio || 1;
  canvas.value.width = Math.round(props.width * ratio);
  canvas.value.height = Math.round(props.height * ratio);
  const context = canvas.value.getContext('2d');
  context.setTransform(ratio, 0, 0, ratio, 0, 0);
  props.draw(context, props.width, props.height);
});
</script>

<template>
  <canvas ref="canvas" :role="label ? 'img' : undefined" :aria-label="label || undefined"
    :aria-hidden="label ? undefined : 'true'"></canvas>
</template>
