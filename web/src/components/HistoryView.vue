<script setup>
import { onMounted, ref } from 'vue';
import HistoryContent from './HistoryContent.vue';

const emit = defineEmits(['close', 'signed-out']);
const dialog = ref();

onMounted(() => dialog.value.showModal());
</script>

<template>
  <dialog ref="dialog" class="history" aria-labelledby="history-title" @close="emit('close')">
    <div class="history-head">
      <h2 id="history-title">History</h2>
      <button type="button" aria-label="Close history" @click="dialog.close()">✕</button>
    </div>
    <HistoryContent @signed-out="emit('signed-out')" />
  </dialog>
</template>
