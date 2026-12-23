<script setup>
import {
  computed, nextTick, onBeforeUnmount, onMounted, ref, watch,
} from 'vue';
import { nextStop, settleStop, stopHeights } from '../sheet.js';

const props = defineProps({
  stop: { type: String, required: true },
  // The aircraft shown in detail, or empty for the list.
  page: { type: String, default: '' },
});
const emit = defineEmits(['update:stop', 'resize', 'peek']);

const root = ref();
const probe = ref();
const content = ref();
const available = ref(0);
const safeBottom = ref(0);
const dragHeight = ref();
let drag;
let suppressClick = false;
let observer;
let listScroll = 0;

const heights = computed(() => stopHeights(available.value, safeBottom.value));
const height = computed(() => dragHeight.value ?? heights.value[props.stop]);
// The map controls stay where the sheet rests, not where a finger is.
watch(() => heights.value[props.stop], (value) => emit('resize', value));
watch(() => heights.value.peek, (value) => emit('peek', value));
// Details and list share one scroller.
watch(() => props.stop, (stop) => { if (stop === 'peek') content.value.scrollTop = 0; });

// Details start at the top; returning to the list restores its position.
watch(() => props.page, async (page, previous) => {
  if (!previous) listScroll = content.value.scrollTop;
  await nextTick();
  content.value.scrollTop = page ? 0 : listScroll;
});

function measure() {
  available.value = root.value.parentElement.clientHeight;
  safeBottom.value = parseFloat(getComputedStyle(probe.value).paddingBottom) || 0;
}

function start(event) {
  if (!event.isPrimary || event.button !== 0) return;
  event.currentTarget.setPointerCapture(event.pointerId);
  suppressClick = false;
  drag = { y: event.clientY, height: height.value, lastY: event.clientY, time: event.timeStamp, velocity: 0 };
}

function move(event) {
  if (!drag) return;
  if (dragHeight.value === undefined && Math.abs(event.clientY - drag.y) < 6) return;
  const elapsed = event.timeStamp - drag.time;
  if (elapsed > 0) drag.velocity = (drag.lastY - event.clientY) / elapsed;
  drag.lastY = event.clientY;
  drag.time = event.timeStamp;
  const wanted = drag.height + drag.y - event.clientY;
  dragHeight.value = Math.min(heights.value.full, Math.max(heights.value.peek, wanted));
}

function end(event) {
  if (!drag) return;
  if (dragHeight.value !== undefined) {
    // A finger that rested before lifting is not a flick.
    const velocity = event.timeStamp - drag.time > 100 ? 0 : drag.velocity;
    emit('update:stop', settleStop(dragHeight.value, velocity, heights.value));
    suppressClick = true;
  }
  drag = undefined;
  dragHeight.value = undefined;
}

// Taps and keyboard activation arrive as clicks.
function tap(event) {
  if (suppressClick && event.detail !== 0) {
    suppressClick = false;
    return;
  }
  emit('update:stop', nextStop(props.stop));
}

onMounted(() => {
  observer = new ResizeObserver(measure);
  observer.observe(root.value.parentElement);
  measure();
});
onBeforeUnmount(() => {
  observer.disconnect();
  emit('resize', 0);
});
</script>

<template>
  <div ref="root" class="sheet" :class="{ dragging: dragHeight !== undefined }"
    :style="{ height: `${height}px` }">
    <span ref="probe" class="safe-probe" aria-hidden="true"></span>
    <button type="button" class="handle" :aria-label="`Resize list, now ${stop}`"
      @pointerdown="start" @pointermove="move" @pointerup="end" @pointercancel="end" @click="tap">
      <span aria-hidden="true"></span>
    </button>
    <div ref="content" class="sheet-content">
      <slot />
    </div>
  </div>
</template>
