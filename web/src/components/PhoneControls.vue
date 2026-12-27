<script setup>
import {
  computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch,
} from 'vue';
import { CLOSED, nextMenu, VIEWS } from '../phone.js';
import PhonePanel from './PhonePanel.vue';

const props = defineProps({
  mode: { type: String, required: true },
  // Height at the bottom taken by the sheet.
  inset: { type: Number, default: 0 },
  // Where the bottom sheet rests; opening it closes what is open here.
  sheet: { type: String, default: 'peek' },
  // Whether the view was moved away from its start.
  moved: { type: Boolean, default: false },
  tiles: { type: Boolean, required: true },
  curtain: { type: String, required: true },
  exaggeration: { type: Number, required: true },
  range: { type: Number, required: true },
  layers: { type: Object, required: true },
  filter: { type: Object, required: true },
  line: { type: Number, required: true },
  online: { type: Boolean, default: undefined },
  onlineNote: { type: String, default: '' },
  onlineQuota: { type: String, default: '' },
  onlineSource: { type: String, default: '' },
  onlineArea: { type: Number, required: true },
});
const emit = defineEmits(['reset', 'legend', 'zoom', 'update:mode', 'update:tiles',
  'update:curtain', 'update:exaggeration', 'update:layers', 'update:filter', 'update:line',
  'update:online', 'update:onlineArea',
  'replay']);

const ICONS = {
  '2d': 'M3 6l6-3 6 3 6-3v15l-6 3-6-3-6 3zM9 3v15M15 6v15',
  '3d': 'M12 2l9 5v10l-9 5-9-5V7zM3 7l9 5 9-5M12 12v10',
  radar: 'M12 3a9 9 0 1 0 9 9M12 7a5 5 0 1 0 5 5M12 12l7-7',
  raw: 'M8 6l-5 6 5 6M16 6l5 6-5 6',
};
const name = computed(() => VIEWS.find(([mode]) => mode === props.mode)[1]);

const menu = shallowRef(CLOSED);
const root = ref();
const viewButton = ref();
const settingsButton = ref();
const act = (action) => { menu.value = nextMenu(menu.value, action); };

// Focus goes back to the button that opened what closes.
function close() {
  if (!menu.value.open) return;
  const button = menu.value.open === 'view' ? viewButton : settingsButton;
  act({ type: 'close' });
  button.value?.focus();
}

async function toggle(which) {
  if (menu.value.open === which) {
    close();
    return;
  }
  act({ type: 'toggle', name: which });
  await nextTick();
  root.value.querySelector('[aria-current="true"], .phone-panel button, .phone-panel input')?.focus();
}

function choose(mode) {
  close();
  emit('update:mode', mode);
}

async function page(next) {
  act({ type: 'page', name: next });
  await nextTick();
  root.value.querySelector('.phone-panel button, .phone-panel input')?.focus();
}

function legend() {
  act({ type: 'close' });
  emit('legend', settingsButton.value);
}

function replay() {
  act({ type: 'close' });
  emit('replay');
}

function arrows(event) {
  const items = [...root.value.querySelectorAll('.view-menu button')];
  const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
  if (!step) return;
  event.preventDefault();
  items[(items.indexOf(document.activeElement) + step + items.length) % items.length].focus();
}

// The map has a shield over it; taps elsewhere close too, and do what they do.
function outside(event) {
  if (menu.value.open && !root.value.contains(event.target)) act({ type: 'close' });
}
function escape(event) {
  if (event.key !== 'Escape' || !menu.value.open) return;
  event.stopPropagation();
  close();
}

watch(() => props.mode, () => act({ type: 'mode' }));
watch(() => props.sheet, (stop) => act({ type: 'sheet', stop }));
onMounted(() => {
  document.addEventListener('pointerdown', outside);
  document.addEventListener('keydown', escape, true);
});
onBeforeUnmount(() => {
  document.removeEventListener('pointerdown', outside);
  document.removeEventListener('keydown', escape, true);
});
</script>

<template>
  <div ref="root" class="phone-controls" :class="{ 'on-raw': mode === 'raw' }" :style="{ '--inset': `${inset}px` }">
    <div v-if="menu.open" class="menu-shield" @click="close"></div>
    <div v-if="menu.open === 'view'" class="view-menu" role="menu" aria-label="View"
      @keydown="arrows">
      <button v-for="[key, title] in VIEWS" :key="key" type="button" role="menuitemradio"
        :aria-checked="key === mode" :aria-current="key === mode" @click="choose(key)">
        <svg viewBox="0 0 24 24" width="22" height="22" aria-hidden="true">
          <path :d="ICONS[key]" />
        </svg>
        <span>{{ title }}</span>
        <span class="check" aria-hidden="true">{{ key === mode ? '✓' : '' }}</span>
      </button>
    </div>
    <PhonePanel v-if="menu.open === 'settings'" :mode="mode" :page="menu.page" :tiles="tiles"
      :curtain="curtain" :exaggeration="exaggeration" :range="range" :layers="layers"
      :filter="filter" :line="line" :online="online" :online-note="onlineNote" :online-quota="onlineQuota" :online-source="onlineSource"
      :online-area="onlineArea" @update:online-area="emit('update:onlineArea', $event)"
      @update:online="emit('update:online', $event)" @page="page" @replay="replay" @legend="legend" @zoom="emit('zoom', $event)"
      @update:tiles="emit('update:tiles', $event)" @update:curtain="emit('update:curtain', $event)"
      @update:exaggeration="emit('update:exaggeration', $event)"
      @update:layers="emit('update:layers', $event)"
      @update:filter="emit('update:filter', $event)" @update:line="emit('update:line', $event)" />
    <button v-if="moved && !menu.open && mode !== 'raw'" type="button" class="recenter"
      aria-label="Back to center" @click="emit('reset')">
      <svg viewBox="0 0 24 24" width="22" height="22" aria-hidden="true">
        <path d="M12 2v4M12 18v4M2 12h4M18 12h4M12 6a6 6 0 1 0 0 12 6 6 0 0 0 0-12Z" />
      </svg>
    </button>
    <div class="phone-buttons">
      <button ref="viewButton" type="button" class="view-button" aria-haspopup="menu"
        :aria-expanded="menu.open === 'view'" :aria-label="`View: ${name}`" @click="toggle('view')">
        <svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true">
          <path :d="ICONS[mode]" />
        </svg>
        {{ name }}
      </button>
      <button v-if="mode !== 'raw'" ref="settingsButton" type="button" class="settings-button"
        aria-haspopup="dialog" :aria-expanded="menu.open === 'settings'"
        aria-label="Settings" @click="toggle('settings')">
        <svg viewBox="0 0 24 24" width="22" height="22" aria-hidden="true">
          <path d="M4 7h10M18 7h2M4 17h2M10 17h10M16 4.500v5M8 14.500v5" />
        </svg>
      </button>
    </div>
  </div>
</template>
