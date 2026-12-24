<script setup>
import { computed } from 'vue';
import { userActions } from '../account.js';

const props = defineProps({
  user: { type: Object, required: true },
  me: { type: Object, required: true },
  busy: { type: Boolean, default: false },
});
const emit = defineEmits(['role', 'disabled', 'new-password', 'delete', 'own-password']);
const actions = computed(() => userActions(props.user, props.me));

// The select shows the stored role until the server has confirmed another.
function pickRole(event) {
  const role = event.target.value;
  event.target.value = props.user.role;
  emit('role', role);
}
</script>

<template>
  <div class="user-actions">
    <template v-if="actions.includes('own-password')">
      <span class="muted">This is you</span>
      <button type="button" @click="emit('own-password')">Change password</button>
    </template>
    <template v-else>
      <select :value="user.role" :disabled="busy" :aria-label="`Role of ${user.username}`"
        @change="pickRole">
        <option value="viewer">Viewer</option>
        <option value="admin">Admin</option>
      </select>
      <button type="button" :disabled="busy" @click="emit('disabled', !user.disabled)">
        {{ user.disabled ? 'Enable' : 'Disable' }}
      </button>
      <button type="button" :disabled="busy" @click="emit('new-password')">New password</button>
      <button type="button" :disabled="busy" @click="emit('delete')">Delete…</button>
    </template>
  </div>
</template>
