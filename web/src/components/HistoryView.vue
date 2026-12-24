<script setup>
import { inject, onMounted, ref } from 'vue';
import HistoryContent from './HistoryContent.vue';

const emit = defineEmits(['close', 'signed-out']);
const dialog = ref();
const flights = inject('flights');

onMounted(() => {
  // Showing the dialog scrolls it to the top; go back to where the list was.
  const at = flights.tab === 'flights' ? flights.scroll : 0;
  dialog.value.showModal();
  dialog.value.scrollTop = at;
});
</script>

<template>
  <dialog ref="dialog" class="history" aria-labelledby="history-title" @close="emit('close')"
    @scroll="flights.scroll = $event.target.scrollTop">
    <div class="history-head">
      <h2 id="history-title">History</h2>
      <button type="button" aria-label="Close history" @click="dialog.close()">✕</button>
    </div>
    <HistoryContent @signed-out="emit('signed-out')" />
  </dialog>
</template>
