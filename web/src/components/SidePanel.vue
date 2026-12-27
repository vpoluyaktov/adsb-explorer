<script setup>
import { inject, ref, watch } from 'vue';
import HistoryContent from './HistoryContent.vue';

const props = defineProps({
  // The selected aircraft, or empty.
  selected: { type: String, default: '' },
  historyOpen: { type: Boolean, required: true },
  // Gives the history pane more room, for the flight list.
  browsing: { type: Boolean, default: false },
  // A past flight is shown, so the list of live aircraft, hidden on the map, is left out.
  past: { type: Boolean, default: false },
});
const emit = defineEmits(['update:historyOpen', 'signed-out']);

const details = ref();
const replaying = inject('replaying', ref(false));
watch(() => props.selected, () => { details.value.scrollTop = 0; });
</script>

<template>
  <aside class="panel" :class="{ browsing: browsing && historyOpen, past }">
    <section v-show="!past" class="pane list-pane" aria-label="Aircraft list">
      <slot name="list" />
    </section>
    <section ref="details" class="pane details-pane" :aria-label="past ? 'Past flight' : 'Selected aircraft'">
      <slot name="details">
        <p class="empty muted">{{ replaying ? 'No aircraft at this time.' : 'No aircraft are being received.' }}</p>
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
