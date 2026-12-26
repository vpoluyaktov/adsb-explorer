<script setup>
import {
  inject, nextTick, onMounted, ref,
} from 'vue';
import {
  failureText, normalizeUsername, roleName, sessionsText, USERNAME_PATTERN, userStatus,
  errorMessage, roleNeedsConfirm,
} from '../account.js';
import {
  changeUser, createUser, deleteUser, fetchUsers, newUserPassword,
} from '../api.js';
import { useMediaQuery } from '../composables/useMediaQuery.js';
import { formatWhen } from '../flights.js';
import OneTimePassword from './OneTimePassword.vue';
import UserActions from './UserActions.vue';
import '../styles/users.css';

const emit = defineEmits(['close', 'own-password']);
const me = inject('me');
const wide = useMediaQuery('(min-width: 700px)');

const dialog = ref();
const confirm = ref();
const users = ref();
const error = ref('');
// Apart from the error of a change, which the reload that follows it must not clear.
const loadError = ref('');
const busy = ref(false);
const adding = ref(false);
const name = ref('');
const role = ref('viewer');
const addError = ref('');
// What waits for a yes: { kind: 'delete' | 'new-password' | 'make-admin', username }.
const asking = ref();
// A password to show once: { username, password }.
const secret = ref();
const oneTime = ref();

// While a password is on show, closing the screen warns first.
function closeScreen() {
  if (secret.value) oneTime.value.warnBeforeClosing();
  else dialog.value.close();
}

// A browser may close the dialog on Escape whatever the page says; it comes back.
function onClose() {
  if (!secret.value) {
    emit('close');
    return;
  }
  dialog.value.showModal();
  oneTime.value.warnBeforeClosing();
}

const lastSeen = (user) => (user.last_login ? formatWhen(user.last_login) : 'Never');

async function load() {
  try {
    const response = await fetchUsers();
    if (!response.ok) throw new Error(await failureText(response));
    users.value = (await response.json()).users;
    loadError.value = '';
  } catch (err) {
    loadError.value = `Could not load the users: ${err.message}`;
  }
}

// Sends one change; returns the response body, {} for none, or undefined when it failed.
async function act(call, show) {
  busy.value = true;
  show.value = '';
  let body;
  try {
    const response = await call();
    if (!response.ok) show.value = await failureText(response);
    else body = response.status === 204 ? {} : await response.json();
  } catch (err) {
    show.value = `Cannot reach the server: ${err.message}`;
  }
  await load();
  busy.value = false;
  return body;
}

async function add() {
  const username = normalizeUsername(name.value);
  if (!USERNAME_PATTERN.test(username)) {
    addError.value = errorMessage(400, 'invalid username');
    return;
  }
  const body = await act(() => createUser(username, role.value), addError);
  if (!body) return;
  secret.value = { username, password: body.password };
  adding.value = false;
  name.value = '';
  role.value = 'viewer';
}

async function ask(kind, username) {
  asking.value = { kind, username };
  await nextTick();
  confirm.value.showModal();
}

async function yes() {
  const { kind, username } = asking.value;
  confirm.value.close();
  if (kind === 'make-admin') {
    await change(username, { role: 'admin' });
    return;
  }
  if (kind === 'delete') {
    await act(() => deleteUser(username), error);
    return;
  }
  const body = await act(() => newUserPassword(username), error);
  if (body) secret.value = { username, password: body.password };
}

const change = (username, changes) => act(() => changeUser(username, changes), error);
const pickRole = (username, next) => (roleNeedsConfirm(next)
  ? ask('make-admin', username) : change(username, { role: next }));

onMounted(() => {
  dialog.value.showModal();
  load();
});
</script>

<template>
  <dialog ref="dialog" class="screen users" aria-labelledby="users-title"
    @cancel.self.prevent="closeScreen" @close.self="onClose">
    <div class="screen-head">
      <h2 id="users-title">Users</h2>
      <button type="button" aria-label="Close users" @click="closeScreen">✕</button>
    </div>

    <OneTimePassword v-if="secret" ref="oneTime" :username="secret.username"
      :password="secret.password" @close="secret = undefined" />

    <div v-show="!secret">

    <button v-if="!adding" type="button" class="primary add-user" @click="adding = true">Add user</button>
    <form v-else class="account-form add-form" @submit.prevent="add">
      <label>
        Username
        <input v-model="name" name="new-username" autocomplete="off" autocapitalize="none"
          autocorrect="off" spellcheck="false" maxlength="32" required>
      </label>
      <label>
        Role
        <select v-model="role">
          <option value="viewer">Viewer: can watch only</option>
          <option value="admin">Admin: controls dongle and users</option>
        </select>
      </label>
      <p v-if="addError" class="form-error" role="alert">⚠ {{ addError }}</p>
      <div class="form-buttons">
        <button type="button" @click="adding = false; addError = ''">Cancel</button>
        <button type="submit" class="primary" :disabled="busy">Create user</button>
      </div>
    </form>

    <p v-if="error" class="form-error" role="alert">⚠ {{ error }}</p>
    <p v-if="loadError" class="form-error" role="alert">⚠ {{ loadError }}</p>
    <p v-else-if="!users" class="muted" role="status">Loading…</p>

    <table v-if="users && wide" class="user-table">
      <thead>
        <tr><th>User</th><th>Status</th><th>Last sign-in</th><th>Actions</th></tr>
      </thead>
      <tbody>
        <tr v-for="user in users" :key="user.username" :class="{ off: user.disabled }">
          <td><strong>{{ user.username }}</strong><small>{{ roleName(user.role) }}</small></td>
          <td>{{ userStatus(user) }}<small>{{ sessionsText(user.sessions) }}</small></td>
          <td>{{ lastSeen(user) }}</td>
          <td>
            <UserActions :user="user" :me="me" :busy="busy" @role="pickRole(user.username, $event)"
              @disabled="change(user.username, { disabled: $event })"
              @new-password="ask('new-password', user.username)"
              @delete="ask('delete', user.username)" @own-password="emit('own-password')" />
          </td>
        </tr>
      </tbody>
    </table>

    <ul v-else-if="users" class="user-cards">
      <li v-for="user in users" :key="user.username" :class="{ off: user.disabled }">
        <p class="user-name"><strong>{{ user.username }}</strong><span>{{ roleName(user.role) }}</span></p>
        <p>{{ userStatus(user) }} · {{ sessionsText(user.sessions) }}</p>
        <p class="muted">Last sign-in: {{ lastSeen(user) }}</p>
        <UserActions :user="user" :me="me" :busy="busy" @role="pickRole(user.username, $event)"
          @disabled="change(user.username, { disabled: $event })"
          @new-password="ask('new-password', user.username)"
          @delete="ask('delete', user.username)" @own-password="emit('own-password')" />
      </li>
    </ul>

    <dialog v-if="asking" ref="confirm" class="confirm" aria-labelledby="ask-title"
      @close.stop="asking = undefined">
      <template v-if="asking.kind === 'delete'">
        <h2 id="ask-title">Delete {{ asking.username }}?</h2>
        <p>{{ asking.username }} is signed out at once and cannot sign in again. This cannot be undone.</p>
        <button type="button" class="primary" @click="yes">Delete {{ asking.username }}</button>
        <button type="button" autofocus @click="confirm.close()">Keep {{ asking.username }}</button>
      </template>
      <template v-else-if="asking.kind === 'make-admin'">
        <h2 id="ask-title">Make {{ asking.username }} an admin?</h2>
        <p>Admins can release the dongle and manage all users, including you.</p>
        <button type="button" class="primary" @click="yes">Make admin</button>
        <button type="button" autofocus @click="confirm.close()">Keep as viewer</button>
      </template>
      <template v-else>
        <h2 id="ask-title">New password for {{ asking.username }}?</h2>
        <p>Their current password stops working and they are signed out.</p>
        <button type="button" class="primary" @click="yes">Make a one-time password</button>
        <button type="button" autofocus @click="confirm.close()">Keep the current one</button>
      </template>
    </dialog>

    </div>
  </dialog>
</template>
