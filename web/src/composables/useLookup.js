import { onScopeDispose, reactive, watch } from 'vue';
import { fetchLookup } from '../api.js';
import { lookupUrl } from '../lookup.js';
import { knownRegistrations, knownTypes } from '../types.js';

// Looks up the aircraft shown in the details. item is a getter.
export function useLookup(item) {
  const state = reactive({
    loading: false, supported: true, aircraft: undefined, route: undefined,
  });
  let hex;
  let callsign;
  // Responses for an earlier aircraft or callsign are dropped.
  let request = 0;

  async function load() {
    request += 1;
    const id = request;
    const url = lookupUrl(hex, callsign);
    state.supported = url !== undefined;
    state.loading = state.supported;
    state.route = undefined;
    if (!url) return;
    let body;
    try {
      const response = await fetchLookup(url);
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      body = await response.json();
    } catch (err) {
      console.warn('lookup failed:', err);
      body = { aircraft: { status: 'unavailable' }, route: { status: 'unavailable' } };
    }
    if (id !== request) return;
    if (body.aircraft.icao_type) knownTypes.set(hex, body.aircraft.icao_type);
    if (body.aircraft.registration) knownRegistrations.set(hex, body.aircraft.registration);
    state.loading = false;
    // A failed refresh for a new callsign keeps the details already shown.
    if (body.aircraft.status !== 'unavailable' || state.aircraft?.status !== 'ok') {
      state.aircraft = body.aircraft;
    }
    state.route = body.route;
  }

  watch(() => [item().hex, item().flight], ([nextHex, flight]) => {
    if (nextHex !== hex) {
      hex = nextHex;
      callsign = flight;
      state.aircraft = undefined;
    } else if (flight && flight !== callsign) {
      // A callsign that drops out for a moment keeps the route.
      callsign = flight;
    } else {
      return;
    }
    load();
  }, { immediate: true });

  // Closing the details also drops anything still on its way.
  onScopeDispose(() => { request += 1; });

  return state;
}
