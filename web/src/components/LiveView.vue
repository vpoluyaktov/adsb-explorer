<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue';
import { logout } from '../api.js';
import { useFarthest } from '../composables/useFarthest.js';
import { useFeed } from '../composables/useFeed.js';
import { useMediaQuery } from '../composables/useMediaQuery.js';
import { decoderNotice } from '../decoder.js';
import { defaultSort, emergencyMeaning, formatText, label, sortAircraft, toggleSort } from '../lib.js';
import {
  load, parseExaggeration, parseMode, parseTiles, save,
} from '../prefs.js';
import AircraftCards from './AircraftCards.vue';
import AircraftDetails from './AircraftDetails.vue';
import AircraftTable from './AircraftTable.vue';
import AltitudeLegend from './AltitudeLegend.vue';
import BottomSheet from './BottomSheet.vue';
import DecoderControl from './DecoderControl.vue';
import HistoryView from './HistoryView.vue';
import Map3D from './Map3D.vue';
import MapControls from './MapControls.vue';
import MapView from './MapView.vue';
import SidePanel from './SidePanel.vue';

// Narrow screens, and phones on their side.
const PHONE_QUERY = '(max-width: 799.98px), '
  + '(orientation: landscape) and (max-height: 499.98px) and (pointer: coarse)';

const emit = defineEmits(['signed-out']);
const { view, trailNotice } = useFeed(() => emit('signed-out'));
const isPhone = useMediaQuery(PHONE_QUERY);
const farthestNm = useFarthest();

const userSort = ref();
const selectedHex = ref();
const selectedLast = ref();
const sheetStop = ref('peek');
const sheetHeight = ref(0);
const sheetPeek = ref(0);
const logoutError = ref('');
const controlError = ref('');
const historyOpen = ref(false);
const mode = ref(parseMode(load('mode')));
const exaggeration = ref(parseExaggeration(load('exaggeration')));
const tiles = ref(parseTiles(load('tiles')));
const map2d = ref();
const map3d = ref();
const mapError = ref('');
// The desktop pane starts open only where it leaves room for the other two.
const historyExpanded = ref(window.innerHeight >= 900);

const sort = computed(() => userSort.value || defaultSort(view.value.receiver));
const sorted = computed(() => sortAircraft(view.value.aircraft, sort.value, view.value.receiver));
const notice = computed(() => decoderNotice(view.value.decoder));
const live = computed(() => view.value.connection === 'live');
const emergencies = computed(() => view.value.aircraft.filter((item) => item.emergency));
const current = computed(() => view.value.aircraft.find((item) => item.hex === selectedHex.value));
const selected = computed(() => {
  if (!selectedHex.value) return undefined;
  return current.value || selectedLast.value || { hex: selectedHex.value };
});
const lost = computed(() => {
  if (current.value) return '';
  return live.value ? 'Signal lost. Showing last received values.' : 'Disconnected. Showing last received values.';
});
const connectionText = computed(() => (
  { connecting: 'Connecting…', live: 'Live', lost: 'Reconnecting…' }[view.value.connection]
));

function select(hex) {
  // Keep the outgoing values in case the aircraft disappears.
  selectedLast.value = view.value.aircraft.find((item) => item.hex === hex);
  selectedHex.value = hex;
  if (hex && sheetStop.value === 'peek') sheetStop.value = 'half';
}

function setMode(next) {
  mapError.value = '';
  mode.value = next;
  save('mode', next);
}

function setExaggeration(next) {
  exaggeration.value = next;
  save('exaggeration', next);
}

function setTiles(next) {
  tiles.value = next;
  save('tiles', next ? 'on' : 'off');
}

function resetView() {
  (mode.value === '3d' ? map3d : map2d).value?.reset();
}

// Falls back to 2D without forgetting the choice.
function failed3d(message) {
  mapError.value = message;
  mode.value = '2d';
}

function showHistory() {
  if (isPhone.value) historyOpen.value = true;
  else historyExpanded.value = true;
}

function changeSort(key) {
  userSort.value = toggleSort(sort.value, key);
}

async function close() {
  const hex = selectedHex.value;
  if (current.value) selectedLast.value = current.value;
  const hadFocus = document.activeElement?.closest('.details');
  select(undefined);
  await nextTick();
  if (hadFocus) document.querySelector(`[data-hex="${CSS.escape(hex)}"]`)?.focus();
}

function onKeydown(event) {
  // Escape in the confirm dialog only cancels the dialog.
  if (event.key === 'Escape' && selectedHex.value && !event.target.closest('dialog')) close();
}

async function signOut() {
  logoutError.value = '';
  try {
    const response = await logout();
    if (!response.ok && response.status !== 401) throw new Error(`HTTP ${response.status}`);
    emit('signed-out');
  } catch (err) {
    logoutError.value = `Logout failed: ${err.message}`;
  }
}

onMounted(() => document.addEventListener('keydown', onKeydown));
onBeforeUnmount(() => document.removeEventListener('keydown', onKeydown));
</script>

<template>
  <div class="live">
    <header class="topbar">
      <img :src="'icon.svg'" alt="" width="32" height="32">
      <h1>ADS-B Explorer</h1>
      <span class="pill" :class="live ? 'good' : 'bad'" role="status">
        <span class="dot" aria-hidden="true"></span>{{ connectionText }}
      </span>
      <button type="button" class="count" :aria-haspopup="isPhone ? 'dialog' : undefined"
        :aria-label="`${live ? view.aircraft.length : 'Unknown number of'} aircraft. Open history`"
        @click="showHistory">
        <span class="count-number">
          <strong>{{ live ? view.aircraft.length : '–' }}</strong>
          <svg viewBox="0 0 12 12" width="12" height="12" aria-hidden="true">
            <path fill="currentColor" d="M0 6h3v6H0zM4.5 0h3v12h-3zM9 3h3v9H9z" />
          </svg>
        </span>
        <span>aircraft</span>
      </button>
      <div class="actions">
        <DecoderControl :decoder="view.decoder" @failed="controlError = $event"
          @signed-out="emit('signed-out')" />
        <button type="button" class="bar-button" @click="signOut">Log out</button>
      </div>
    </header>

    <p v-if="notice" class="strip" :class="notice.tone" role="status">{{ notice.text }}</p>
    <p v-if="controlError" class="strip warn" role="alert">{{ controlError }}</p>
    <p v-if="logoutError" class="strip warn" role="alert">{{ logoutError }}</p>
    <p v-if="trailNotice" class="strip warn" role="alert">{{ trailNotice }}</p>
    <p v-if="mapError" class="strip warn" role="alert">{{ mapError }}</p>
    <div v-if="emergencies.length" class="emergency-banner" role="alert">
      <button v-for="item in emergencies" :key="item.hex" type="button" @click="select(item.hex)">
        ⚠ {{ label(item) }}: squawk {{ formatText(item.squawk) }},
        {{ emergencyMeaning(item) || item.emergency }}
      </button>
      <small>This is the received squawk code, which can be set in error.</small>
    </div>

    <main class="stage">
      <div class="map-area">
        <div class="map2d" :class="{ 'map-hidden': mode === '3d' }">
          <MapView ref="map2d" :view="view" :selected="selectedHex" :tiles="tiles" :inset="isPhone ? sheetHeight : 0"
            :farthest-nm="farthestNm" :covered="isPhone ? sheetPeek : 0" @select="select" />
        </div>
        <Map3D v-if="mode === '3d'" ref="map3d" :view="view" :selected="selectedHex"
          :farthest-nm="farthestNm" :covered="isPhone ? sheetPeek : 0"
          :inset="isPhone ? sheetHeight : 0" :exaggeration="exaggeration" :tiles="tiles"
          @select="select" @failed="failed3d" />
        <AltitudeLegend />
        <MapControls :mode="mode" :exaggeration="exaggeration"
          :compact="isPhone && sheetStop !== 'peek'"
          :inset="isPhone ? sheetHeight : 0" @update:mode="setMode"
          @update:exaggeration="setExaggeration" :tiles="tiles" @update:tiles="setTiles"
          @reset="resetView" />
      </div>

      <BottomSheet v-if="isPhone" v-model:stop="sheetStop" :page="selectedHex" @resize="sheetHeight = $event"
        @peek="sheetPeek = $event">
        <AircraftDetails v-if="selected" :item="selected" :receiver="view.receiver"
          :status="lost" @close="close" />
        <AircraftCards v-show="!selected" :aircraft="sorted" :receiver="view.receiver"
          :sort="sort" :selected="selectedHex" @select="select" @sort="changeSort" />
      </BottomSheet>
      <SidePanel v-else v-model:history-open="historyExpanded" :selected="selectedHex"
        @signed-out="emit('signed-out')">
        <template #list>
          <AircraftTable :aircraft="sorted" :receiver="view.receiver" :sort="sort"
            :selected="selectedHex" @select="select" @sort="changeSort" />
        </template>
        <template v-if="selected" #details>
          <AircraftDetails :item="selected" :receiver="view.receiver" :status="lost" @close="close" />
        </template>
      </SidePanel>
    </main>
    <HistoryView v-if="isPhone && historyOpen" @close="historyOpen = false" @signed-out="emit('signed-out')" />
  </div>
</template>
