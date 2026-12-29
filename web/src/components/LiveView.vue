<script setup>
import {
  computed, defineAsyncComponent, inject, nextTick, onBeforeUnmount, onMounted, provide, ref,
  shallowRef, watch,
} from 'vue';
import { isAdmin } from '../account.js';
import { useFarthest } from '../composables/useFarthest.js';
import { useFeed } from '../composables/useFeed.js';
import { useFlights } from '../composables/useFlights.js';
import { useProximity } from '../composables/useProximity.js';
import { useMediaQuery } from '../composables/useMediaQuery.js';
import { useOnline } from '../composables/useOnline.js';
import { decoderNotice } from '../decoder.js';
import { createDirector } from '../direction.js';
import { joinSources } from '../join.js';
import { loadPart } from '../lazy.js';
import {
  defaultSort,
  emergencyMeaning,
  formatText,
  label,
  nextSelection,
  sortAircraft,
  toggleSort,
} from '../lib.js';
import {
  load, loadView, parseArea, parseCurtain, parseExaggeration, parseMode, parseTiles, save,
} from '../prefs.js';
import { sourceOf, splitOnline, withinArea } from '../online.js';
import { nearestByHex } from '../proximity.js';
import { replaySelection } from '../replay/selection.js';
import { forgetAtReplayEdges, keepOwnChoice } from '../selection.js';
import { parseBound, parseLayers, parseLine } from '../radar/features.js';
import { RANGE } from '../radar/projection.js';
import AccountMenu from './AccountMenu.vue';
import AircraftCards from './AircraftCards.vue';
import AircraftDetails from './AircraftDetails.vue';
import AircraftTable from './AircraftTable.vue';
import BottomSheet from './BottomSheet.vue';
import DecoderControl from './DecoderControl.vue';
import FlightDetails from './FlightDetails.vue';
import HistoryView from './HistoryView.vue';
import LoadFailed from './LoadFailed.vue';
import Map3D from './Map3D.vue';
import MapView from './MapView.vue';
import PastFlightBar from './PastFlightBar.vue';
import PhoneControls from './PhoneControls.vue';
import ProximityNotice from './ProximityNotice.vue';
import SidePanel from './SidePanel.vue';

// Narrow screens, and phones on their side.
const PHONE_QUERY = '(max-width: 799.98px), '
  + '(orientation: landscape) and (max-height: 499.98px) and (pointer: coarse)';

// Loaded only when the radar is first opened.
const lazy = (part, load) => defineAsyncComponent({
  loader: () => loadPart(part, load), errorComponent: LoadFailed,
});
const RadarView = lazy('radar', () => import('./RadarView.vue'));
const RawView = lazy('raw', () => import('./RawView.vue'));
const ReplaySession = lazy('replay', () => import('./ReplaySession.vue'));
// The raw list ends above its footer, which is on one row with the View button.
const RAW_PX = 6;

const NONE = new Map();

const emit = defineEmits(['signed-out']);
const me = inject('me');
const admin = computed(() => isAdmin(me.value));
const { view, trailNotice, paintOnline } = useFeed(() => emit('signed-out'));
const isPhone = useMediaQuery(PHONE_QUERY);
// Which views were moved away from where they start.
const moved = ref({});
const setMoved = (name, value) => { moved.value = { ...moved.value, [name]: value }; };
// Too short for the raw list and the sheet together.
const isShort = useMediaQuery('(max-height: 639.98px)');
const farthestNm = useFarthest();

const userSort = ref();
const selectedHex = ref();
const selectedLast = ref();
const sheetStop = ref('peek');
const sheetHeight = ref(0);
const sheetPeek = ref(0);
const controlError = ref('');
const historyOpen = ref(false);
const exaggeration = ref(parseExaggeration(load('exaggeration')));
const curtain = ref(parseCurtain(load('curtain')));
const tiles = ref(parseTiles(load('tiles')));
const map2d = ref();
const map3d = ref();
const radar = ref();
const layers = ref(parseLayers(load('radar.layers')));
const bounds = ref({ low: parseBound(load('radar.low')), high: parseBound(load('radar.high')) });
const line = ref(parseLine(load('radar.line')));
// The scope keeps its own saved view; this is its range for the controls.
const range = ref(loadView('radar')?.range ?? RANGE.initial);
const mapError = ref('');
// The desktop pane starts open only where it leaves room for the other two.
const historyExpanded = ref(window.innerHeight >= 900);

// The switch is this device's; the server says whether there is anything to switch.
const onlineChosen = ref(load('online') === 'on');
const onlineArea = ref(parseArea(load('onlineArea')));
const onlineAvailable = computed(() => Boolean(me.value?.online));
const onlineOn = computed(() => onlineAvailable.value && onlineChosen.value);

const mode = ref(parseMode(load('mode')));
// A replay: what was asked of the chooser, what it shows in place of the live data, and the
// height of its bar.
const replayAsked = shallowRef();
const replayView = shallowRef();
const replayHeight = ref(0);
// The same for the list, the details and the count, which change once a second at most.
const replayList = shallowRef();
function showReplay(next, figures) {
  replayView.value = next;
  if (figures || !next) replayList.value = next;
}
const replayPart = ref();
// Raw is live only; the replay waits behind it.
const replaying = computed(() => mode.value !== 'raw' && Boolean(replayView.value));
provide('replaying', replaying);
// Whether the bar at the top says so: also while the replay is still loading.
const inReplay = computed(() => mode.value !== 'raw'
  && (Boolean(replayView.value) || replayHeight.value > 0));
// The phone without its list of aircraft, which gives the room to the map: Radar, and a replay.
const listless = computed(() => isPhone.value && (mode.value === 'radar' || inReplay.value));
// What the maps and lists show: the replay while there is one.
const shown = computed(() => (mode.value === 'raw' ? view.value
  : replayList.value ?? view.value));

const flights = useFlights({
  onUnauthorized: () => emit('signed-out'),
  colors: () => view.value.colors,
  // Leaves the map free for the track.
  onOpen: () => {
    // A past flight has no raw messages; the choice is kept.
    if (mode.value === 'raw') mode.value = '2d';
    historyOpen.value = false;
    sheetStop.value = 'peek';
  },
});
provide('flights', flights);
function openReplay(day) {
  flights.close();
  historyOpen.value = false;
  if (mode.value === 'raw') mode.value = '2d';
  sheetStop.value = 'peek';
  replayAsked.value = { day };
}
provide('openReplay', openReplay);
function closeReplay() {
  replayAsked.value = undefined;
}
watch(() => flights.past, (past) => { if (past) closeReplay(); });
// Room at the foot of the views: the sheet's and the bar's.
const inset = computed(() => (sheetShown.value ? sheetHeight.value : 0) + replayHeight.value);
// Without the list a sheet lies over the map for a while only and does not reframe it.
const covered = computed(() => (sheetShown.value && !listless.value ? sheetPeek.value : 0)
  + replayHeight.value);
// Every snapshot brings a new object for the same place.
let place;
const station = computed(() => {
  const next = view.value.receiver;
  if (next?.lat !== place?.lat || next?.lon !== place?.lon) place = next;
  return place;
});
const scale = () => ({ '2d': map2d, '3d': map3d, radar })[mode.value]?.value?.pixelsPerNm?.();

const marked = computed(() => (flights.past ? undefined : selectedHex.value));
const page = computed(() => (flights.past ? `past-${flights.past.id}` : selectedHex.value));

const pairs = useProximity(view, () => Boolean(flights.past) || replaying.value);
const near = computed(() => nearestByHex(pairs.value));

// Raw messages and past flights have none. Kept apart from view, so that trails, proximity,
// zoom, automatic selection, the banner and the saved view never see them.
const showsOnline = computed(() => onlineOn.value && mode.value !== 'raw' && !flights.past
  && !replaying.value);
const feed = useOnline(() => showsOnline.value);
// Whose name the credit, the legend and the details give.
const source = computed(() => sourceOf(feed.source.value || me.value?.online_source));
// Colors for all the service knows, also those heard here or gone for a moment.
watch(() => feed.aircraft.value, (aircraft) => paintOnline(onlineOn.value
  ? [...new Set([...aircraft.map((item) => item.hex), ...feed.history().keys()])] : []));
// Narrowed to the chosen area here, so that every view and count agrees.
// Always the same during a replay, which the live data must not redraw.
const NOTHING = { drawn: [], listed: [] };
const online = computed(() => (replaying.value ? NOTHING : splitOnline(view.value.aircraft,
  showsOnline.value ? withinArea(feed.aircraft.value, view.value.receiver, onlineArea.value) : [])));
// Trails with the parts of both sources, for drawing only.
const trailMemory = new Map();
const joined = computed(() => (replaying.value ? { online: NOTHING.drawn } : showsOnline.value ? joinSources({
  own: view.value.trails,
  aircraft: view.value.aircraft,
  drawn: online.value.drawn,
  store: feed.history(),
  now: feed.now.value,
}, trailMemory) : { trails: view.value.trails, online: online.value.drawn }));
// Without a received direction one is filled in, the same for every view.
const ownDirector = createDirector();
const onlineDirector = createDirector();
const drawnOnline = computed(() => onlineDirector.all(joined.value.online, (item) => item.trail));
// The live aircraft are hidden while a past flight is shown.
const rawMapView = computed(() => {
  if (flights.past) return { ...view.value, aircraft: [], trails: new Map() };
  if (replayView.value) return replayView.value;
  return showsOnline.value ? { ...view.value, trails: joined.value.trails } : view.value;
});
const mapView = computed(() => {
  const shownView = rawMapView.value;
  const aircraft = ownDirector.all(shownView.aircraft,
    (item) => shownView.trails.get(item.hex));
  return aircraft === shownView.aircraft ? shownView : { ...shownView, aircraft };
});

const sort = computed(() => userSort.value || defaultSort(shown.value.receiver));
const onlineSorted = computed(() => sortAircraft(online.value.listed, sort.value,
  view.value.receiver));
const sorted = computed(() => sortAircraft(shown.value.aircraft, sort.value, shown.value.receiver));
const notice = computed(() => decoderNotice(view.value.decoder, admin.value));
const live = computed(() => view.value.connection === 'live');
const emergencies = computed(() => view.value.aircraft.filter((item) => item.emergency));
const replayEmergencies = computed(() => replayList.value?.aircraft
  .filter((item) => item.emergency) ?? []);
const current = computed(() => {
  const chosen = (item) => item.hex === selectedHex.value;
  const own = shown.value.aircraft.find(chosen);
  if (own) return ownDirector.one(own, shown.value.trails?.get(own.hex));
  return drawnOnline.value.find(chosen) ?? online.value.listed.find(chosen);
});
// Whether an aircraft missing from the list has really gone.
const fresh = computed(() => replaying.value
  || (live.value && Boolean(view.value.decoder?.ok)));
const selected = computed(() => {
  if (!selectedHex.value) return undefined;
  return current.value || selectedLast.value || { hex: selectedHex.value };
});
const lost = computed(() => {
  if (current.value) return '';
  if (replaying.value) return 'Not in the replay at this time. Showing the last values.';
  return `${live.value ? 'Not receiving' : 'Disconnected'}. Showing last received values.`;
});
const connectionText = computed(() => (
  { connecting: 'Connecting…', live: 'Live', lost: 'Reconnecting…' }[view.value.connection]
));

// Whether the selection was made here rather than by the user.
const automatic = ref(false);
// A replay passes through hundreds of aircraft, so that it looks up only one the user picks.
const lookUp = replaySelection(replaying, automatic, selectedHex);
// Without the list only the user selects, so that nothing is looked up unasked.
keepOwnChoice(listless, automatic, selectedHex);
// What was chosen live is not taken into a replay, nor the other way round.
forgetAtReplayEdges(() => Boolean(replayView.value), selectedHex, () => flights.close());

// On a low phone on its side there is no room for both the replay bar and the sheet.
const isTiny = useMediaQuery('(max-height: 399.98px)');
const tinyReplay = computed(() => isPhone.value && isTiny.value && replaying.value);
const sheetShown = computed(() => {
  if (!isPhone.value) return false;
  if (mode.value === 'raw') return !isShort.value;
  return !listless.value || Boolean(flights.past || selectedHex.value);
});
// Nothing lies along the bottom edge, so the map stays clear of the home indicator itself.
const bare = computed(() => listless.value && !sheetShown.value && !replayHeight.value);

// Keeps the latest values, to show if the aircraft stops being reported.
function show(hex) {
  selectedHex.value = hex;
  const item = shown.value.aircraft.find((other) => other.hex === hex)
    ?? online.value.listed.find((other) => other.hex === hex);
  if (item || selectedLast.value?.hex !== hex) selectedLast.value = item;
}

function select(hex, { raise = true } = {}) {
  if (hex) flights.close();
  // The sheet that comes only with the choice opens far enough to read it.
  const opens = listless.value && !selectedHex.value;
  automatic.value = false;
  show(hex);
  if (hex && raise && (opens || sheetStop.value === 'peek')) sheetStop.value = 'half';
}

// Leaves the map, the sheet and the focus where they are.
function autoSelect() {
  // A chosen online aircraft stays; one is never chosen here.
  if (online.value.listed.some((item) => item.hex === selectedHex.value)) {
    show(selectedHex.value);
    return;
  }
  const next = nextSelection(selectedHex.value, sorted.value,
    { phone: isPhone.value, listless: listless.value, fresh: fresh.value });
  if (next !== selectedHex.value) automatic.value = true;
  show(next);
}

watch(shown, autoSelect, { immediate: true });
watch(listless, () => {
  historyOpen.value = false;
  sheetStop.value = 'peek';
  autoSelect();
});
// A live emergency chosen during a replay is shown live.
function selectLive(hex) {
  closeReplay();
  showReplay();
  select(hex);
}
watch(online, () => {
  if (selectedHex.value) show(selectedHex.value);
});
watch(isPhone, (phone) => {
  // The phone shows the list until the user picks an aircraft.
  if (phone && automatic.value) select(undefined);
  autoSelect();
});

// Selects one of a close pair and brings both into the picture.
async function showPair({ a, b }) {
  select(a.hex, { raise: false });
  await nextTick();
  ({ '2d': map2d, '3d': map3d, radar })[mode.value]?.value?.frame?.([a.hex, b.hex]);
}

function setMode(next) {
  mapError.value = '';
  // Raw messages are live only.
  if (next === 'raw') {
    flights.close();
    replayPart.value?.pause?.();
  }
  mode.value = next;
  save('mode', next);
}

function setExaggeration(next) {
  exaggeration.value = next;
  save('exaggeration', next);
}

function setCurtain(next) {
  curtain.value = next;
  save('curtain', next);
}

function setOnlineArea(next) {
  onlineArea.value = next;
  save('onlineArea', next);
}

function setOnline(next) {
  onlineChosen.value = next;
  save('online', next ? 'on' : 'off');
  if (next) return;
  // An online aircraft that was chosen goes with the layer.
  const gone = online.value.listed.some((item) => item.hex === selectedHex.value);
  feed.clear();
  if (gone) {
    selectedHex.value = undefined;
    selectedLast.value = undefined;
    autoSelect();
  }
}

function setTiles(next) {
  tiles.value = next;
  save('tiles', next ? 'on' : 'off');
}

function resetView() {
  ({ '2d': map2d, '3d': map3d, radar })[mode.value]?.value?.reset?.();
}

function setLayers(next) {
  layers.value = next;
  save('radar.layers', JSON.stringify(next));
}

function setBounds(next) {
  bounds.value = next;
  save('radar.low', next.low ?? '');
  save('radar.high', next.high ?? '');
}

function setLine(next) {
  line.value = next;
  save('radar.line', next);
}

// What the scope shows, which for a past flight is not the remembered live range.
const shownRange = ref(range.value);

function setRange(next) {
  range.value = next;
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
  const hadFocus = document.activeElement?.closest('.details');
  select(undefined);
  await nextTick();
  if (!hadFocus) return;
  (document.querySelector(`[data-hex="${CSS.escape(hex)}"]`)
    ?? document.querySelector('.view-button'))?.focus();
}

function onKeydown(event) {
  // Escape in the confirm dialog only cancels the dialog.
  if (event.key === 'Escape' && isPhone.value && selectedHex.value
    && !flights.past && !event.target.closest('dialog')) close();
}

onMounted(() => document.addEventListener('keydown', onKeydown));
onBeforeUnmount(() => {
  document.removeEventListener('keydown', onKeydown);
  flights.dispose();
});
</script>

<template>
  <div class="live" :class="{ scope: mode === 'radar', 'in-replay': replaying, bare, 'replay-picked': tinyReplay && selectedHex }">
    <header class="topbar">
      <img :src="'icon.svg'" alt="" width="32" height="32">
      <h1>ADS-B Explorer</h1>
      <span v-if="mode === 'raw'" class="pill" :class="live ? 'good' : 'bad'" role="status">
        <span class="dot" aria-hidden="true"></span>{{ connectionText }}
      </span>
      <template v-else>
        <button type="button" class="pill pill-button"
          :class="inReplay ? 'replaying' : live ? 'good' : 'bad'"
          :aria-label="inReplay ? 'Replay: back to live' : `${connectionText} Open replay`"
          :aria-haspopup="inReplay ? undefined : 'dialog'"
          :title="inReplay ? 'Back to live' : 'Open replay'"
          @click="inReplay ? closeReplay() : (replayAsked = {})">
          <span v-if="!inReplay" class="dot" aria-hidden="true"></span>
          {{ inReplay ? 'Replay' : connectionText }}
        </button>
        <span class="visually-hidden" role="status">{{ inReplay ? 'Replay' : connectionText }}</span>
      </template>
      <button type="button" class="count" :class="{ 'with-online': online.listed.length }"
        :aria-haspopup="isPhone ? 'dialog' : undefined"
        :aria-label="`${live ? shown.aircraft.length : 'Unknown number of'} aircraft${online.listed.length ? `, ${online.listed.length} more online` : ''}. Open history`"
        @click="showHistory">
        <span class="count-number">
          <strong>{{ live || replaying ? shown.aircraft.length : '–' }}</strong>
          <svg viewBox="0 0 12 12" width="12" height="12" aria-hidden="true">
            <path fill="currentColor" d="M0 6h3v6H0zM4.5 0h3v12h-3zM9 3h3v9H9z" />
          </svg>
        </span>
        <span class="count-label">aircraft<span v-if="online.listed.length" class="count-online">
          +{{ online.listed.length }} online</span></span>
      </button>
      <div class="actions">
        <DecoderControl v-if="admin" :decoder="view.decoder" @failed="controlError = $event"
          @signed-out="emit('signed-out')" />
        <AccountMenu @signed-out="emit('signed-out')" />
      </div>
    </header>

    <p v-if="notice" class="strip" :class="notice.tone" role="status">{{ notice.text }}</p>
    <p v-if="controlError" class="strip warn" role="alert">{{ controlError }}</p>
    <p v-if="trailNotice" class="strip warn" role="alert">{{ trailNotice }}</p>
    <p v-if="mapError" class="strip warn" role="alert">{{ mapError }}</p>
    <div v-if="emergencies.length" class="emergency-banner" role="alert">
      <button v-for="item in emergencies" :key="item.hex" type="button"
        @click="replaying ? selectLive(item.hex) : select(item.hex)">
        ⚠ {{ replaying ? 'Live now: ' : '' }}{{ label(item) }}: squawk {{ formatText(item.squawk) }},
        {{ emergencyMeaning(item) || item.emergency }}
      </button>
      <small>This is the received squawk code, which can be set in error.</small>
    </div>

    <div v-if="replayEmergencies.length && replaying" class="emergency-banner">
      <button v-for="item in replayEmergencies" :key="item.hex" type="button"
        @click="select(item.hex)">
        ⚠ Replay: {{ label(item) }}, emergency during this flight
      </button>
    </div>

    <PastFlightBar v-if="flights.past" :past="flights.past" @retry="flights.retry()"
      @close="flights.close()" />

    <main class="stage">
      <div class="map-area">
        <div class="map2d" :class="{ 'map-hidden': mode !== '2d' }">
          <MapView ref="map2d" :active="mode === '2d'" :phone="isPhone" :view="mapView" :selected="marked" :flight="flights.drawing" :tiles="tiles" :pairs="pairs"
            :online="drawnOnline" :credit="showsOnline" :source="source"
            :inset="inset"
            :farthest-nm="farthestNm" :covered="covered" @select="select"
            @moved="setMoved('2d', $event)" />
        </div>
        <Map3D v-if="mode === '3d'" ref="map3d" :phone="isPhone" :view="mapView" :selected="marked" :flight="flights.drawing"
          :farthest-nm="farthestNm" :covered="covered"
          :inset="inset" :exaggeration="exaggeration" :tiles="tiles"
          :curtain="curtain" :pairs="pairs" :online="drawnOnline" :credit="showsOnline" :source="source"
          @select="select" @failed="failed3d" @moved="setMoved('3d', $event)" />
        <RawView v-if="mode === 'raw'" :view="view" :selected="selectedHex" :can-control="admin" :phone="isPhone"
          :inset="(sheetShown ? sheetHeight : 0) + RAW_PX" @select="select($event, { raise: false })"
          @signed-out="emit('signed-out')" />
        <RadarView v-if="mode === 'radar'" ref="radar" :view="mapView" :selected="marked"
          :flight="flights.drawing" :covered="covered"
          :inset="inset" :layers="layers" :filter="bounds" :line="line"
          :range="range" :phone="isPhone" :pairs="pairs" :online="drawnOnline" :online-available="onlineAvailable" :credit="showsOnline" :source="source" :shown-range="shownRange"
          @moved="setMoved('radar', $event)" @update:range="setRange" @shown="shownRange = $event" @select="select"
          @signed-out="emit('signed-out')" />
        <ProximityNotice v-show="mode !== 'raw'" :pairs="pairs" :class="`in-${mode}`" @choose="showPair" />
        <PhoneControls :mode="mode" :inset="(sheetShown ? sheetHeight : 0) + replayHeight"
          :sheet="sheetStop" :moved="Boolean(moved[mode])" :tiles="tiles" :curtain="curtain"
          :exaggeration="exaggeration" :range="shownRange" :layers="layers" :filter="bounds"
          :line="line" :online="onlineAvailable ? onlineOn : undefined" :online-note="feed.note.value" :online-quota="feed.quota.value" :online-source="source.name"
          :online-area="onlineArea" @update:online-area="setOnlineArea"
          @update:online="setOnline" @reset="resetView" @legend="radar?.openLegend?.($event)"
          @zoom="radar?.zoom?.($event)" @update:mode="setMode" @update:tiles="setTiles"
          @update:curtain="setCurtain" @update:exaggeration="setExaggeration"
          @update:layers="setLayers" @update:filter="setBounds" @update:line="setLine" />
        <ReplaySession v-if="replayAsked" ref="replayPart" :request="replayAsked" :mode="mode"
          :receiver="station" :colors="view.colors" :scale="scale"
          :bottom="sheetShown ? sheetHeight : 0" @view="showReplay"
          @height="replayHeight = $event" @close="closeReplay" @signed-out="emit('signed-out')" />
      </div>

      <BottomSheet v-if="sheetShown" v-model:stop="sheetStop" :page="page" @resize="sheetHeight = $event"
        @peek="sheetPeek = $event">
        <FlightDetails v-if="flights.past" :past="flights.past" />
        <AircraftDetails :look-up="lookUp" :source="source" :colors="shown.colors" v-else-if="selected" :item="selected" :receiver="shown.receiver"
          :status="lost" closable @close="close" />
        <AircraftCards :colors="shown.colors" :near="mode === 'raw' ? NONE : near" v-if="!listless" v-show="!selected && !flights.past" :aircraft="sorted" :receiver="shown.receiver"
          :online="onlineSorted" :sort="sort" :selected="selectedHex" @select="select" @sort="changeSort" />
      </BottomSheet>
      <SidePanel v-else-if="!isPhone" v-model:history-open="historyExpanded" :selected="page"
        :browsing="flights.tab === 'flights'" :past="Boolean(flights.past)"
        @signed-out="emit('signed-out')">
        <template #list>
          <AircraftTable :colors="shown.colors" :near="mode === 'raw' ? NONE : near" :aircraft="sorted" :receiver="shown.receiver" :sort="sort"
            :online="onlineSorted" :selected="marked" @select="select" @sort="changeSort" />
        </template>
        <template v-if="flights.past || selected" #details>
          <FlightDetails v-if="flights.past" :past="flights.past" />
          <AircraftDetails :look-up="lookUp" :source="source" v-else-if="selected" :colors="shown.colors" :item="selected" :receiver="shown.receiver" :status="lost" />
        </template>
      </SidePanel>
    </main>
    <HistoryView v-if="isPhone && historyOpen" @close="historyOpen = false" @signed-out="emit('signed-out')" />
  </div>
</template>
