<script setup>
import { reactive, ref } from 'vue';
import { failureText, MIN_PASSWORD, passwordProblem } from '../account.js';
import { changePassword } from '../api.js';

const props = defineProps({
  username: { type: String, required: true },
  // Said of the current password, e.g. when it is a one-time one.
  currentLabel: { type: String, default: 'Current password' },
});
const emit = defineEmits(['changed']);

const fields = reactive({ current: '', next: '', repeat: '' });
const error = ref('');
const busy = ref(false);

async function submit() {
  error.value = passwordProblem(fields, props.username);
  if (error.value) return;
  busy.value = true;
  try {
    const response = await changePassword(fields.current, fields.next);
    if (response.ok) {
      emit('changed');
      return;
    }
    error.value = await failureText(response);
  } catch (err) {
    error.value = `Cannot reach the server: ${err.message}`;
  }
  busy.value = false;
}
</script>

<template>
  <form class="account-form" @submit.prevent="submit">
    <!-- Tells the password manager whose password this is. -->
    <input class="visually-hidden" type="text" name="username" autocomplete="username"
      :value="username" readonly tabindex="-1" aria-hidden="true">
    <label>
      {{ currentLabel }}
      <input v-model="fields.current" type="password" name="current-password"
        autocomplete="current-password" required>
    </label>
    <label>
      New password
      <input v-model="fields.next" type="password" name="new-password"
        autocomplete="new-password" required>
      <small class="muted">At least {{ MIN_PASSWORD }} characters</small>
    </label>
    <label>
      New password again
      <input v-model="fields.repeat" type="password" name="repeat-password"
        autocomplete="new-password" required>
    </label>
    <p v-if="error" class="form-error" role="alert">⚠ {{ error }}</p>
    <button type="submit" class="primary" :disabled="busy">
      {{ busy ? 'Saving…' : 'Change password' }}
    </button>
  </form>
</template>
