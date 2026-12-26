<script setup>
import {
  inject, onMounted, ref,
} from 'vue';
import { reloadFor } from '../lazy.js';

// Set for a screen that opens over the app: {part, close}.
const screen = inject('lazyScreen', null);
const dialog = ref();
const offline = !navigator.onLine;

onMounted(() => dialog.value?.showModal?.());
</script>

<template>
  <component :is="screen ? 'dialog' : 'div'" ref="dialog" class="load-failed"
    :class="screen ? 'confirm' : 'in-place'" @cancel.prevent="screen?.close()">
    <p role="alert">
      {{ offline ? 'You are offline, so this could not be loaded.' : 'This could not be loaded.' }}
    </p>
    <div class="load-failed-actions">
      <button type="button" class="primary" @click="reloadFor(screen?.part)">Reload</button>
      <button v-if="screen" type="button" @click="screen.close()">Close</button>
    </div>
  </component>
</template>
