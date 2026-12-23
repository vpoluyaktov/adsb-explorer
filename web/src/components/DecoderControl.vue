<script setup>
import { computed, ref } from 'vue';
import { setDecoder } from '../api.js';
import { decoderControl } from '../decoder.js';

const props = defineProps({
  decoder: { type: Object, default: undefined },
  // Height of whatever covers the bottom of the map.
  inset: { type: Number, default: 0 },
});
const emit = defineEmits(['failed', 'signed-out']);

const dialog = ref();
const busy = ref(false);
const control = computed(() => decoderControl(props.decoder));

async function send(action) {
  busy.value = true;
  emit('failed', '');
  try {
    const response = await setDecoder(action);
    if (response.status === 401) {
      emit('signed-out');
      return;
    }
    if (!response.ok) {
      const body = await response.json().catch(() => ({}));
      throw new Error(body.error || `HTTP ${response.status}`);
    }
  } catch (err) {
    emit('failed', `Could not ${action} the decoder: ${err.message}`);
  } finally {
    busy.value = false;
  }
}

// Releasing interrupts reception, so it asks first. Starting does not.
function press() {
  if (control.value.action === 'stop') dialog.value.showModal();
  else send('start');
}

function release() {
  dialog.value.close();
  send('stop');
}
</script>

<template>
  <div v-if="control" class="decoder-control" :style="{ '--inset': `${inset}px` }">
    <button type="button" class="decoder-button" :class="control.action" :disabled="busy" @click="press">
      {{ busy ? 'Working…' : control.label }}
    </button>
    <dialog ref="dialog" class="confirm" aria-labelledby="confirm-title">
      <h2 id="confirm-title">Release the dongle?</h2>
      <p>Aircraft reception stops until you start the decoder again.</p>
      <button type="button" class="danger" @click="release">Yes, release it</button>
      <button type="button" autofocus @click="dialog.close()">Keep receiving</button>
    </dialog>
  </div>
</template>
