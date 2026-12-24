<script setup>
import {
  onMounted, provide, ref, shallowRef,
} from 'vue';
import { fetchMe, onSession } from './api.js';
import ForcedPassword from './components/ForcedPassword.vue';
import LiveView from './components/LiveView.vue';
import LoginView from './components/LoginView.vue';

const state = ref('checking');
const error = ref('');
const me = shallowRef();
provide('me', me);

onSession((event) => {
  if (event.type === 'me') {
    me.value = event.me;
    if (event.me.must_change_password) state.value = 'password';
  } else if (event.type === 'password') {
    state.value = 'password';
  } else if (state.value !== 'checking') {
    state.value = 'login';
  }
});

async function check() {
  state.value = 'checking';
  error.value = '';
  try {
    const response = await fetchMe();
    if (response.status === 401) state.value = 'login';
    else if (response.ok) {
      me.value = await response.json();
      state.value = me.value.must_change_password ? 'password' : 'live';
    } else throw new Error(`HTTP ${response.status}`);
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
  <ForcedPassword v-else-if="state === 'password'" @signed-out="state = 'login'" @changed="loggedIn" />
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
