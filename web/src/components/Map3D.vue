<script setup>
import { onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { loadPart } from '../lazy.js';
import LoadFailed from './LoadFailed.vue';
import { sourceOf } from '../online.js';
import { knownRegistrations } from '../types.js';

const props = defineProps({
  view: { type: Object, required: true },
  selected: { type: String, default: undefined },
  farthestNm: { type: Number, default: undefined },
  // Height at the bottom that framing keeps clear.
  covered: { type: Number, default: 0 },
  // Height of whatever covers the bottom now, for the attribution.
  inset: { type: Number, default: 0 },
  exaggeration: { type: Number, required: true },
  // Which trails have a wall hanging from them: 'off', 'selected' or 'all'.
  curtain: { type: String, default: 'off' },
  // Whether the street map is shown.
  tiles: { type: Boolean, default: true },
  // A past flight to show instead of live aircraft; see flightDrawing.
  flight: { type: Object, default: undefined },
  pairs: { type: Array, required: true },
  online: { type: Array, default: () => [] },
  credit: { type: Boolean, default: false },
  // The phone layout draws aircraft larger.
  phone: { type: Boolean, default: false },
  // The online service, whose name is given.
  source: { type: Object, default: () => sourceOf() },
});
const emit = defineEmits(['select', 'failed', 'moved']);

const container = ref();
const labels = ref();
const loading = ref(true);
// The code of the view did not arrive, which is no fault of WebGL.
const unloaded = ref(false);
let scene;
let unmounted = false;

const state = () => ({
  view: props.view,
  selected: props.selected,
  farthestNm: props.farthestNm,
  covered: props.covered,
  exaggeration: props.exaggeration,
  tiles: props.tiles,
  curtain: props.curtain,
  flight: props.flight,
  pairs: props.pairs,
  online: props.online,
  credit: props.credit,
  phone: props.phone,
  source: props.source,
});

function fail(message) {
  if (!unmounted) emit('failed', message);
}

onMounted(async () => {
  // MapLibre needs WebGL 2; ask before downloading it.
  const probe = document.createElement('canvas').getContext('webgl2');
  if (!probe) {
    fail('3D needs WebGL, which is not available here.');
    return;
  }
  // Phones allow only a few contexts, so free this one at once.
  probe.getExtension('WEBGL_lose_context')?.loseContext();
  let createScene;
  try {
    ({ createScene } = await loadPart('3d', () => import('../map3d/scene.js')));
  } catch {
    // loadPart has logged it.
    loading.value = false;
    unloaded.value = true;
    return;
  }
  if (unmounted) return;
  try {
    scene = createScene({
      container: container.value,
      labels: labels.value,
      onSelect: (hex) => emit('select', hex),
      onFail: fail,
      onMoved: (value) => emit('moved', value),
    });
    loading.value = false;
    scene.update(state());
  } catch (err) {
    console.warn('starting the 3D view failed:', err);
    fail(`The 3D view could not start: ${err.message}`);
  }
});
onBeforeUnmount(() => {
  emit('moved', false);
  unmounted = true;
  scene?.destroy();
});
watch(() => [props.view, props.selected, props.farthestNm, props.covered, props.exaggeration,
  props.tiles, props.curtain, props.flight, props.pairs,
  props.online, props.credit,
  props.source, props.phone, knownRegistrations.size], () => scene?.update(state()));

defineExpose({
  reset: () => scene?.reset(),
  frame: (hexes) => scene?.frame(hexes),
  pixelsPerNm: () => scene?.pixelsPerNm(),
});
</script>

<template>
  <div class="map3d" :style="{ '--inset': `${inset}px` }">
    <div class="map3d-canvas">
      <div ref="container"></div>
    </div>
    <div ref="labels" class="labels3d" aria-hidden="true"></div>
    <p v-if="loading" class="map3d-loading" role="status">Loading 3D…</p>
    <LoadFailed v-if="unloaded" />
  </div>
</template>
