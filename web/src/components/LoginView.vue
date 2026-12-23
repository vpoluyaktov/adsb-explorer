<script setup>
import { ref } from 'vue';
import { login } from '../api.js';

const emit = defineEmits(['signed-in']);
const username = ref('admin');
const password = ref('');
const error = ref('');
const busy = ref(false);

function failureMessage(response) {
  switch (response.status) {
    case 401:
      return 'Invalid username or password.';
    case 429: {
      const seconds = Number(response.headers.get('Retry-After'));
      const wait = seconds > 0 ? `in ${Math.ceil(seconds / 60)} min` : 'later';
      return `Too many attempts. Try again ${wait}.`;
    }
    default:
      return `Login failed (HTTP ${response.status}).`;
  }
}

async function submit() {
  error.value = '';
  busy.value = true;
  try {
    const response = await login(username.value, password.value);
    if (response.ok) {
      emit('signed-in');
      return;
    }
    error.value = failureMessage(response);
  } catch (err) {
    error.value = `Cannot reach the server: ${err.message}`;
  }
  busy.value = false;
}
</script>

<template>
  <main class="login">
    <form @submit.prevent="submit">
      <img :src="'icon.svg'" alt="" width="72" height="72">
      <h1>ADS-B Explorer</h1>
      <p class="muted">Live aircraft from your own antenna</p>
      <label>
        Username
        <input v-model="username" name="username" autocomplete="username"
          autocapitalize="none" autocorrect="off" required>
      </label>
      <label>
        Password
        <input v-model="password" name="password" type="password"
          autocomplete="current-password" required>
      </label>
      <button type="submit" class="primary" :disabled="busy">
        {{ busy ? 'Logging in…' : 'Log in' }}
      </button>
      <p class="error" role="alert">{{ error }}</p>
    </form>
  </main>
</template>
