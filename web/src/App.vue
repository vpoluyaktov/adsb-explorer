<script setup>
import { onMounted, ref } from 'vue';
import { fetchMe } from './api.js';
import LiveView from './components/LiveView.vue';
import LoginView from './components/LoginView.vue';

const state = ref('checking');
const error = ref('');

async function check() {
  state.value = 'checking';
  error.value = '';
  try {
    const response = await fetchMe();
    if (response.status === 401) state.value = 'login';
    else if (response.ok) state.value = 'live';
    else throw new Error(`HTTP ${response.status}`);
  } catch (err) {
    error.value = `Cannot reach the server: ${err.message}`;
    state.value = 'error';
  }
}

function loggedIn() {
  // Loads the page afresh, so that a build deployed since it was opened takes over. The
  // relative address keeps any path prefix and leaves /login behind.
  location.replace('./');
}

onMounted(check);
</script>

<template>
  <LiveView v-if="state === 'live'" @signed-out="state = 'login'" />
  <LoginView v-else-if="state === 'login'" @signed-in="loggedIn" />
  <main v-else class="splash">
    <img :src="'icon.svg'" alt="" width="72" height="72">
    <p v-if="state === 'checking'" role="status">Loading…</p>
    <template v-else>
      <p role="alert">{{ error }}</p>
      <button type="button" class="primary" @click="check">Try again</button>
    </template>
  </main>
</template>
