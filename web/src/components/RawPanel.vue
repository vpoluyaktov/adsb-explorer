<script setup>
// The breakdown of one message as a part of the page, below the list.
import { computed } from 'vue';
import {
  bitsOf, contentBits, fieldGroups, isEmergency, kindKey, kindName, partName, timeText,
} from '../raw/format.js';

const props = defineProps({
  // None while nothing has arrived.
  message: { type: Object, default: undefined },
  sender: { type: String, default: '' },
  signal: { type: String, default: '' },
  // Whether the user chose this message; else it follows the latest one.
  pinned: { type: Boolean, default: false },
  // Whether there is a message to step to.
  older: { type: Boolean, default: false },
  newer: { type: Boolean, default: false },
  // Messages received since the list was held for the chosen one.
  arrived: { type: Number, default: 0 },
  // Said to screen readers after a step.
  said: { type: String, default: '' },
});
const emit = defineEmits(['step', 'latest']);

const groups = computed(() => (props.message
  ? fieldGroups(props.message.hex, props.message.df, props.message.fields) : []));
const content = computed(() => (props.message
  ? contentBits(props.message.hex, props.message.df, props.message.fields)
  : { segments: [], colors: new Map() }));
const rangeText = ([from, to]) => (from === to ? `bit ${from}` : `bits ${from}–${to}`);
const fieldBits = ([from, to]) => bitsOf(props.message.hex).slice(from - 1, to);
const colorClass = (color) => (color === undefined ? 'plain' : `f${color}`);

// With a modifier the arrows belong to the browser.
function arrow(event, way) {
  if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
  event.preventDefault();
  emit('step', way);
}
</script>

<template>
  <section class="raw-panel" aria-label="Message breakdown" @keydown.left="arrow($event, 'older')"
    @keydown.right="arrow($event, 'newer')">
    <p v-if="!message" class="raw-waiting">Waiting for a message…</p>
    <template v-else>
      <header :class="[`k-${kindKey(message.kind)}`, { emergency: isEmergency(message) }]">
        <div class="raw-line">
          <span class="raw-chip">{{ kindName(message.kind) }}</span>
          <strong>{{ sender }}</strong>
          <!-- Not disabled: the focus stays on a button that reaches the end. -->
          <button type="button" class="raw-step" title="Older message of this aircraft"
            :aria-disabled="!older" @click="emit('step', 'older')">
            ‹ Previous
          </button>
          <button type="button" class="raw-step" title="Newer message of this aircraft"
            :aria-disabled="!newer" @click="emit('step', 'newer')">
            Next ›
          </button>
          <span class="raw-pin">
            <button v-if="pinned" type="button" class="raw-show" @click="emit('latest')">
              Show latest<template v-if="arrived"> ({{ arrived > 999 ? '999+' : arrived }} new)</template>
            </button>
            <span v-else class="raw-latest">Latest</span>
          </span>
        </div>
        <div class="raw-line">
          <p class="raw-meaning" :title="message.text">{{ message.text }}</p>
          <p class="raw-when">{{ timeText(message.t) }}<template v-if="signal">, {{ signal }}</template></p>
        </div>
      </header>
      <div class="raw-panel-body" tabindex="0" aria-label="Parts and fields">
        <!-- Every part has its own column, so that none moves when another is missing. -->
        <ul class="raw-parts">
          <li v-for="group in groups" :key="group.part" :class="`hex-${group.part}`">
            <p class="raw-name">
              <span>{{ partName(group.part, message.df) }}</span>
              <code v-if="group.part === 'data'">{{ group.text }}</code>
            </p>
            <code v-if="group.part === 'data'" class="raw-bits">
              <span v-for="segment in content.segments" :key="segment.from" class="raw-bit"
                :class="colorClass(segment.color)">{{ segment.bits }}</span>
            </code>
            <code v-else class="raw-big">{{ group.text }}</code>
          </li>
        </ul>
        <div class="raw-groups">
          <dl v-for="group in groups.filter((item) => item.fields.length)" :key="group.part"
            :class="`hex-${group.part}`" :aria-label="partName(group.part, message.df)">
            <div v-for="field in group.fields" :key="field.bits[0]">
              <dt>{{ field.name }} <small>{{ rangeText(field.bits) }}</small></dt>
              <dd>
                <template v-if="group.part === 'data'">
                  <code class="raw-bit" :class="colorClass(content.colors.get(field.bits[0]))">{{ fieldBits(field.bits) }}</code>
                  =
                </template>
                <code>{{ field.value }}</code>{{ ' ' }}<span v-if="field.text">{{ field.text }}</span>
              </dd>
            </div>
          </dl>
        </div>
      </div>
    </template>
    <p class="visually-hidden" role="status">{{ said }}</p>
  </section>
</template>
