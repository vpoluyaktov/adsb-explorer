import {
  computed, reactive, ref, shallowRef, watch,
} from 'vue';
import { fetchFlight, fetchFlights } from '../api.js';
import { colorOf } from '../colors.js';
import {
  appendPage, emptyFilters, filterError, flightDrawing, flightsUrl,
} from '../flights.js';
import { learnZone, receiverZone } from './receiverZone.js';

const TYPING_MS = 300;

// The flight search and the past flight being shown. It outlives the history view, so that a
// phone finds its search again after looking at a flight.
export function useFlights({ onUnauthorized, onOpen, colors }) {
  const tab = ref('summary');
  const filters = reactive(emptyFilters());
  const items = shallowRef([]);
  const next = ref('');
  const recording = ref(true);
  const loading = ref(false);
  const error = ref('');
  const loaded = ref(false);
  const past = shallowRef();
  let loadedAt = 0;
  let failedMore = false;
  // Answers to an earlier search are dropped.
  let request = 0;
  let timer;

  // Returns the body, or undefined once signed out.
  async function read(response) {
    if (response.status === 401) {
      onUnauthorized();
      return undefined;
    }
    if (!response.ok) throw new Error(`HTTP ${response.status}`);
    return response.json();
  }

  async function load(more = false) {
    clearTimeout(timer);
    request += 1;
    const id = request;
    error.value = '';
    if (filterError(filters)) {
      loading.value = false;
      return;
    }
    loading.value = true;
    try {
      const url = flightsUrl(filters, more ? next.value : '', new Date(), receiverZone.value);
      const body = await read(await fetchFlights(url));
      if (id !== request || !body) return;
      learnZone(body);
      items.value = more ? appendPage(items.value, body.flights) : body.flights;
      next.value = body.next;
      recording.value = body.recording;
      loaded.value = true;
      if (!more) loadedAt = Date.now();
    } catch (err) {
      console.warn('searching flights failed:', err);
      failedMore = more;
      if (id === request) error.value = `Flights are unavailable: ${err.message}`;
    }
    if (id === request) loading.value = false;
  }

  watch(filters, () => {
    // What is listed no longer matches what is asked for.
    request += 1;
    items.value = [];
    next.value = '';
    loaded.value = false;
    loading.value = true;
    error.value = '';
    clearTimeout(timer);
    timer = setTimeout(() => load(), TYPING_MS);
  });

  async function open(flightId, summary) {
    const color = (flight) => colorOf(colors(), flight || { hex: '' });
    past.value = { id: flightId, flight: summary, loading: true, error: '' };
    onOpen();
    const chosen = past.value;
    try {
      const response = await fetchFlight(flightId);
      if (past.value !== chosen) return;
      if (response.status === 404) {
        past.value = { ...chosen, loading: false, error: 'This flight is no longer stored.' };
        return;
      }
      const body = await read(response);
      if (past.value !== chosen || !body) return;
      const { track, ...flight } = body;
      past.value = {
        id: flightId,
        flight,
        loading: false,
        error: '',
        drawing: flightDrawing(flightId, track, color(flight), undefined, receiverZone.value),
      };
    } catch (err) {
      console.warn('loading the flight failed:', err);
      if (past.value === chosen) {
        past.value = { ...chosen, loading: false, error: `The track is unavailable: ${err.message}` };
      }
    }
  }

  // What the maps draw: undefined while live, and empty until the track has arrived.
  let empty;
  const drawing = computed(() => {
    if (!past.value) return undefined;
    if (past.value.drawing) return past.value.drawing;
    if (empty?.id !== past.value.id) empty = flightDrawing(past.value.id, [], '');
    return empty;
  });

  // Loads on showing the list, and refreshes a first page that has aged.
  function show() {
    const stale = items.value.length <= 50 && Date.now() - loadedAt > 30000;
    if (!loaded.value || stale) load();
  }

  return reactive({
    tab,
    filters,
    items,
    next,
    recording,
    loading,
    error,
    loaded,
    past,
    drawing,
    scroll: 0,
    load,
    reload: () => load(failedMore),
    show,
    open,
    retry: () => open(past.value.id, past.value.flight),
    close: () => { past.value = undefined; },
    clear: () => Object.assign(filters, emptyFilters()),
    dispose: () => clearTimeout(timer),
  });
}
