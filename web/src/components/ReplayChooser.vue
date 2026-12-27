<script setup>
import {
  computed, onMounted, reactive, ref, shallowRef,
} from 'vue';
import { fetchReplayDays } from '../api.js';
import { formatDay } from '../history.js';
import { quickChoices, rangeOf, wholeDay } from '../replay/chooser.js';
import { dayIn, knownZone, zoneNote } from '../zone.js';

const props = defineProps({
  // The day asked for, if the chooser was opened for one.
  day: { type: String, default: '' },
  // What was chosen last, to start from.
  chosen: { type: Object, default: undefined },
  skipQuiet: { type: Boolean, required: true },
});
const emit = defineEmits(['start', 'cancel', 'update:skipQuiet', 'signed-out']);

const dialog = ref();
const form = reactive({ day: '', from: '00:00', to: '00:00' });
const known = shallowRef();
const error = ref('');

const zone = computed(() => known.value?.zone);
const days = computed(() => known.value?.days ?? []);
const quick = computed(() => quickChoices(days.value, zone.value));
const range = computed(() => rangeOf(form, zone.value));
const note = computed(() => (known.value ? zoneNote(zone.value) : ''));

const set = ({ day, from, to }) => Object.assign(form, { day, from, to });
const isChosen = (choice) => ['day', 'from', 'to'].every((name) => form[name] === choice[name]);

async function read(response) {
  if (response.status === 401) {
    emit('signed-out');
    return undefined;
  }
  if (response.status === 503) throw new Error('No flight history is available.');
  if (!response.ok) throw new Error(`The replay is unavailable: HTTP ${response.status}`);
  return response.json();
}

async function load() {
  error.value = '';
  try {
    const body = await read(await fetchReplayDays());
    if (!body) return;
    known.value = {
      zone: knownZone(body.time_zone),
      // Newest first.
      days: [...body.days].reverse(),
      newest: Date.parse(body.last) / 1000,
    };
    if (!days.value.length) return;
    if (days.value.includes(props.day)) set(wholeDay(props.day));
    else if (props.chosen && days.value.includes(props.chosen.day)) set(props.chosen);
    else if (quick.value.length) set(quick.value[0]);
    else set(wholeDay(days.value[0]));
  } catch (err) {
    console.warn('loading the replay choices failed:', err);
    error.value = err.message;
  }
}

function start() {
  if (!range.value) return;
  const { newest, zone: itsZone } = known.value;
  // Never into the future: a range that reaches to now ends at the newest data.
  const to = Math.min(range.value.to, newest);
  if (to <= range.value.from) {
    error.value = 'Nothing is stored for these times yet.';
    return;
  }
  emit('start', {
    from: range.value.from, to, zone: itsZone, chosen: { ...form },
  });
}

onMounted(() => {
  dialog.value.showModal();
  load();
});

const dayName = (day) => (day === dayIn(new Date(), zone.value) ? `Today, ${formatDay(day)}` : formatDay(day));
</script>

<template>
  <dialog ref="dialog" class="replay-chooser" aria-labelledby="replay-title"
    @close="emit('cancel')">
    <form @submit.prevent="start">
      <div class="replay-head">
        <h2 id="replay-title">Replay</h2>
        <button type="button" aria-label="Close" @click="dialog.close()">✕</button>
      </div>
      <p v-if="!known && !error" class="muted" role="status">Loading…</p>
      <p v-else-if="known && !days.length" class="muted">No flights are stored yet.</p>
      <template v-else-if="known">
        <div v-if="quick.length" class="chips" role="group" aria-label="Quick choices">
          <button v-for="choice in quick" :key="choice.name" type="button"
            :aria-pressed="isChosen(choice)" @click="set(choice)">{{ choice.name }}</button>
          <button type="button" :aria-pressed="form.from === '00:00' && form.to === '00:00'"
            @click="set(wholeDay(form.day))">Whole day</button>
        </div>
        <label class="replay-field">
          <span>Day</span>
          <select v-model="form.day">
            <option v-for="day in days" :key="day" :value="day">{{ dayName(day) }}</option>
          </select>
        </label>
        <div class="replay-times">
          <label class="replay-field">
            <span>From</span>
            <input v-model="form.from" type="time" required>
          </label>
          <label class="replay-field">
            <span>To</span>
            <input v-model="form.to" type="time" required>
          </label>
        </div>
        <p v-if="!range" class="error" role="alert">“To” must be after “From”.</p>
        <label class="replay-field replay-check">
          <input type="checkbox" :checked="skipQuiet"
            @change="emit('update:skipQuiet', $event.target.checked)">
          <span>Skip quiet times</span>
        </label>
        <p v-if="note" class="muted zone-note">{{ note }}</p>
      </template>
      <p v-if="error" class="error" role="alert">{{ error }}</p>
      <button v-if="error && !known" type="button" class="primary" @click="load">Retry</button>
      <button v-else type="submit" class="primary" :disabled="!days.length || !range">Start</button>
    </form>
  </dialog>
</template>
