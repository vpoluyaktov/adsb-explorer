// Online aircraft (GET /api/online), kept apart from what the own receiver hears. No DOM access.
import { formatClock } from './flights.js';
import { hasPosition } from './lib.js';

// Older than this, a reported position is gone.
export const MAX_AGE_S = 60;
export const DEFAULT_REFRESH_S = 10;
const MIN_REFRESH_S = 2;
export const ONLINE_CREDIT = '<a href="https://adsb.lol" target="_blank" rel="noopener">adsb.lol</a> (ODbL)';

// What the squawk codes of an emergency are called, as readsb names them.
const SQUAWKS = { 7500: 'hijack', 7600: 'radio_failure', 7700: 'general' };

// The seconds after which to ask again, whatever the answer says.
export const refreshSeconds = (refresh) => (
  Number.isFinite(refresh) ? Math.max(MIN_REFRESH_S, refresh) : DEFAULT_REFRESH_S
);

// The aircraft of an answer, marked, with the time it came.
export const received = (aircraft, at) => (Array.isArray(aircraft) ? aircraft : [])
  .filter((item) => item?.hex && hasPosition(item))
  .map((item) => ({
    ...item, emergency: SQUAWKS[item.squawk], online: true, received: at,
  }));

// Those whose position is still fresh at now, in milliseconds.
export const stillFresh = (aircraft, now) => aircraft
  .filter((item) => (item.seen_pos ?? 0) + (now - item.received) / 1000 <= MAX_AGE_S);

// Own reception comes first. listed: what the list shows besides the own aircraft. drawn: what
// the maps mark, which includes a position for an own aircraft that has none.
export function splitOnline(own, online) {
  const heard = new Map(own.map((item) => [item.hex, item]));
  return {
    listed: online.filter((item) => !heard.has(item.hex)),
    drawn: online.filter((item) => !heard.has(item.hex) || !hasPosition(heard.get(item.hex))),
  };
}

// The line below the switch; empty when there is nothing to say. Times are the device's.
export function onlineNote({ state, resumes } = {}, locale) {
  if (state === 'unavailable') return 'adsb.lol does not answer';
  if (state !== 'limit') return '';
  if (Number.isNaN(Date.parse(resumes))) return 'Paused: daily limit reached';
  return `Paused until ${formatClock(resumes, locale)}: daily limit reached`;
}
