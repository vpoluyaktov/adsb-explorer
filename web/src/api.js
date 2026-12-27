import { sessionEvent } from './account.js';

// All URLs are relative so the app works under any path prefix.
const JSON_HEADERS = { 'Content-Type': 'application/json' };

let listener = () => {};
// Told when a response shows that the session ended, needs a new password or who it is.
export const onSession = (fn) => { listener = fn; };

async function request(url, options) {
  const response = await fetch(url, options);
  const event = await sessionEvent(response);
  if (event) listener(event);
  return response;
}

const send = (method, url, body) => request(url, {
  method, headers: JSON_HEADERS, body: JSON.stringify(body),
});
const userURL = (username) => `api/users/${encodeURIComponent(username)}`;

export async function fetchMe(options) {
  const response = await request('api/me', options);
  if (response.ok && response.clone) listener({ type: 'me', me: await response.clone().json() });
  return response;
}

export const changePassword = (current, next) => send('POST', 'api/password', { current, new: next });
export const fetchUsers = () => request('api/users');
export const createUser = (username, role) => send('POST', 'api/users', { username, role });
export const changeUser = (username, changes) => send('PATCH', userURL(username), changes);
export const newUserPassword = (username) => send('POST', `${userURL(username)}/password`, {});
export const deleteUser = (username) => request(userURL(username), { method: 'DELETE' });
export const fetchTrails = () => request('api/trails');
export const fetchLookup = (url) => request(url);
export const fetchOnline = () => request('api/online');
export const fetchOnlineTrails = () => request('api/online/trails');
export const fetchHistory = () => request('api/history');
export const fetchFlights = (url) => request(url);
export const fetchFlight = (id) => request(`api/flights/${encodeURIComponent(id)}`);
export const fetchReplay = (from, to, signal) => request(
  `api/replay?${new URLSearchParams({ from, to })}`, { signal },
);
export const fetchReplayActivity = (from, to) => request(
  `api/replay/activity?${new URLSearchParams({ from, to })}`,
);
export const fetchReplayDays = () => request('api/replay/days');
export const fetchAirspace = () => request('api/airspace');
export const fetchWeather = () => request('api/weather');
export const setDecoder = (action) => request('api/decoder', {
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
