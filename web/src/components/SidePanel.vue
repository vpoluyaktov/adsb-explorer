<script setup>
import { ref, watch } from 'vue';
import HistoryContent from './HistoryContent.vue';

const props = defineProps({
  // The selected aircraft, or empty.
  selected: { type: String, default: '' },
  historyOpen: { type: Boolean, required: true },
});
const emit = defineEmits(['update:historyOpen', 'signed-out']);

const details = ref();
watch(() => props.selected, () => { details.value.scrollTop = 0; });
</script>

<template>
  <aside class="panel">
    <section class="pane list-pane" aria-label="Aircraft list">
      <slot name="list" />
    </section>
    <section ref="details" class="pane details-pane" aria-label="Selected aircraft">
      <slot name="details">
        <p class="empty muted">Select an aircraft on the map or in the list.</p>
      </slot>
    </section>
    <section class="pane history-pane">
      <h2>
        <button type="button" :aria-expanded="historyOpen"
          @click="emit('update:historyOpen', !historyOpen)">
          History <span aria-hidden="true">{{ historyOpen ? '▾' : '▸' }}</span>
        </button>
      </h2>
      <HistoryContent v-if="historyOpen" :refresh-ms="60000" @signed-out="emit('signed-out')" />
    </section>
  </aside>
</template>
