// All URLs are relative so the app works under any path prefix.
const JSON_HEADERS = { 'Content-Type': 'application/json' };

export const fetchMe = (options) => fetch('api/me', options);
export const fetchTrails = () => fetch('api/trails');
export const fetchLookup = (url) => fetch(url);
export const fetchHistory = () => fetch('api/history');
export const fetchFlights = (url) => fetch(url);
export const fetchFlight = (id) => fetch(`api/flights/${encodeURIComponent(id)}`);
export const fetchAirspace = () => fetch('api/airspace');
export const setDecoder = (action) => fetch('api/decoder', {
  method: 'POST',
  headers: JSON_HEADERS,
  body: JSON.stringify({ action }),
});
export const logout = () => fetch('api/logout', { method: 'POST' });
export const login = (username, password) => fetch('api/login', {
  method: 'POST',
  headers: JSON_HEADERS,
  body: JSON.stringify({ username, password }),
});
