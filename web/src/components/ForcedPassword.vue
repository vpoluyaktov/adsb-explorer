<script setup>
import { inject, ref } from 'vue';
import { logout } from '../api.js';
import PasswordForm from './PasswordForm.vue';

const emit = defineEmits(['changed', 'signed-out']);
const me = inject('me');
const error = ref('');

async function signOut() {
  error.value = '';
  try {
    const response = await logout();
    if (!response.ok && response.status !== 401) throw new Error(`HTTP ${response.status}`);
    emit('signed-out');
  } catch (err) {
    error.value = `Logout failed: ${err.message}`;
  }
}
</script>

<template>
  <main class="login">
    <div class="login-card">
      <h1>Set your password</h1>
      <p class="muted">You signed in as <strong>{{ me?.username }}</strong> with a one-time
        password. Choose your own to continue.</p>
      <PasswordForm :username="me?.username ?? ''" current-label="One-time password"
        @changed="emit('changed')" />
      <button type="button" @click="signOut">Log out</button>
      <p v-if="error" class="form-error" role="alert">⚠ {{ error }}</p>
    </div>
  </main>
</template>
