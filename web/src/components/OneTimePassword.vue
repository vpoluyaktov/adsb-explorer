<script setup>
import { onBeforeUnmount, onMounted, ref } from 'vue';
import { copyText } from '../account.js';

const props = defineProps({
  username: { type: String, required: true },
  password: { type: String, required: true },
});
const emit = defineEmits(['close']);

const field = ref();
const title = ref();
const closing = ref(false);
const copied = ref('');

// The last resort without HTTPS: select the text and use the old copy command.
function copySelected() {
  field.value.focus();
  field.value.setSelectionRange(0, props.password.length);
  return document.execCommand('copy');
}

async function copy() {
  const ok = await copyText(props.password,
    { clipboard: navigator.clipboard, fallback: copySelected });
  copied.value = ok ? 'Copied.' : 'Could not copy. Select the password and copy it by hand.';
}

const warn = (event) => event.preventDefault();

onMounted(() => {
  title.value.focus();
  window.addEventListener('beforeunload', warn);
});
onBeforeUnmount(() => window.removeEventListener('beforeunload', warn));

// Asked to close by the screen around it: warns first.
defineExpose({ warnBeforeClosing: () => { closing.value = true; } });
</script>

<template>
  <section class="one-time" aria-labelledby="one-time-title">
    <h3 id="one-time-title" ref="title" tabindex="-1">One-time password for {{ username }}</h3>
    <p>Give it to them now. <strong>It cannot be shown again.</strong> They choose their own
      password when they first sign in.</p>
    <input ref="field" class="secret" type="text" readonly :value="password"
      aria-label="One-time password" @focus="$event.target.select()">
    <p v-if="copied" role="status">{{ copied }}</p>
    <template v-if="!closing">
      <button type="button" class="primary" @click="copy">Copy</button>
      <button type="button" @click="closing = true">Done</button>
    </template>
    <template v-else>
      <p class="form-error" role="alert">⚠ Close without it? You would have to make a new one.</p>
      <button type="button" class="primary" @click="closing = false">Go back</button>
      <button type="button" @click="emit('close')">I have it, close</button>
    </template>
  </section>
</template>
