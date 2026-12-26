<script setup>
import {
  computed, defineAsyncComponent, inject, nextTick, provide, ref,
} from 'vue';
import { isAdmin, roleDescription, roleName } from '../account.js';
import { logout } from '../api.js';
import { loadPart, takeResume } from '../lazy.js';
import LoadFailed from './LoadFailed.vue';
import PasswordForm from './PasswordForm.vue';

const UsersView = defineAsyncComponent({
  loader: () => loadPart('users', () => import('./UsersView.vue')), errorComponent: LoadFailed,
});

const emit = defineEmits(['signed-out']);
const me = inject('me');
const admin = computed(() => isAdmin(me.value));
const menu = ref();
const password = ref();
// The screen opened from the menu: 'password' or 'users'.
const screen = ref(takeResume());
provide('lazyScreen', { part: 'users', close: () => { screen.value = ''; } });
const done = ref('');
const error = ref('');

function open() {
  done.value = '';
  error.value = '';
  menu.value.showModal();
}

async function show(name) {
  menu.value.close();
  screen.value = name;
  if (name !== 'password') return;
  await nextTick();
  password.value.showModal();
}

function changed() {
  password.value.close();
  done.value = 'Password changed. Other devices were signed out.';
  menu.value.showModal();
}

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
  <div>
    <button type="button" class="bar-button account" aria-haspopup="dialog"
      :aria-label="`Account: ${me?.username}`" @click="open">
      <svg viewBox="0 0 24 24" width="22" height="22" aria-hidden="true">
        <path fill="currentColor" d="M12 12a4.5 4.5 0 1 0 0-9 4.5 4.5 0 0 0 0 9Zm0 2c-4.4 0-8 2.4-8 5.4V21h16v-1.6c0-3-3.6-5.4-8-5.4Z" />
      </svg>
      <span>{{ me?.username }}</span>
    </button>

    <dialog ref="menu" class="account-menu" aria-label="Account" @click.self="menu.close()">
      <div class="account-card">
        <p class="account-name"><strong>{{ me?.username }}</strong></p>
        <p class="muted">{{ roleName(me?.role) }}: {{ roleDescription(me?.role) }}</p>
        <p v-if="done" class="form-done" role="status">✓ {{ done }}</p>
        <button type="button" @click="show('password')">Change password</button>
        <button v-if="admin" type="button" @click="show('users')">Users</button>
        <button type="button" @click="signOut">Log out</button>
        <p v-if="error" class="form-error" role="alert">⚠ {{ error }}</p>
        <button type="button" class="account-cancel" @click="menu.close()">Close</button>
      </div>
    </dialog>

    <dialog v-if="screen === 'password'" ref="password" class="screen narrow"
      aria-labelledby="password-title" @close="screen = ''">
      <div class="screen-head">
        <h2 id="password-title">Change password</h2>
        <button type="button" aria-label="Close" @click="password.close()">✕</button>
      </div>
      <PasswordForm :username="me.username" @changed="changed" />
    </dialog>

    <UsersView v-if="screen === 'users' && admin" @close="screen = ''" @own-password="show('password')" />
  </div>
</template>
