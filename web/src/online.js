// Online aircraft (GET /api/online), kept apart from what the own receiver hears. No DOM access.
import { formatClock } from './flights.js';
import { extendTrails, hasPosition, mergeTrails } from './lib.js';
import { smoothPath } from './smooth.js';

// Older than this, a reported position is gone.
export const MAX_AGE_S = 60;
// Shorter than own trails: planes long out of view clutter the map.
export const TRAIL_AGE_S = 180;
export const DEFAULT_REFRESH_S = 10;
const MIN_REFRESH_S = 2;
export const ONLINE_CREDIT = '<a href="https://adsb.lol" target="_blank" rel="noopener">adsb.lol</a> (ODbL)';

// What the squawk codes of an emergency are called, as readsb names them.
const SQUAWKS = { 7500: 'hijack', 7600: 'radio_failure', 7700: 'general' };

// The seconds after which to ask again, whatever the answer says.
export const refreshSeconds = (refresh) => (
  Number.isFinite(refresh) ? Math.max(MIN_REFRESH_S, refresh) : DEFAULT_REFRESH_S
);

// The aircraft of an answer, marked, with the time it came and, where the answer says when it
// was made (Unix seconds), the time of the position.
export const received = (aircraft, at, time) => (Array.isArray(aircraft) ? aircraft : [])
  .filter((item) => item?.hex && hasPosition(item))
  .map((item) => ({
    ...item,
    emergency: SQUAWKS[item.squawk],
    online: true,
    received: at,
    ...(Number.isFinite(time) ? { t: Math.floor(time - (item.seen_pos ?? 0)) } : {}),
  }));

// The store of online trails, apart from the own one, is extended by the rules the server
// follows: a point for each new position, with the direction as reported.
export function extendOnlineTrails(store, items, now) {
  extendTrails(store, items.map((item) => ({ ...item, current_track: item.track })), now,
    TRAIL_AGE_S);
}

// Adds what the server kept to what has come in meanwhile, without going back in time.
export const mergeOnlineTrails = (loaded, store, now) => mergeTrails(loaded ?? {}, store, now,
  TRAIL_AGE_S);

// The trail that ends where the aircraft is drawn: none of it lies ahead of the marker.
export function attachedTrail(points = [], item) {
  const trail = points.filter((point) => !(point.t > item.t));
  const last = trail[trail.length - 1];
  if (last && (last.lat !== item.lat || last.lon !== item.lon)) {
    const end = { t: item.t ?? last.t, lat: item.lat, lon: item.lon };
    if (Number.isFinite(item.altitude)) end.alt = item.altitude;
    if (Number.isFinite(item.track)) end.track = item.track;
    trail.push(end);
  }
  return trail;
}

const sameTrail = (a, b) => a.length === b.length && a.every((point, i) => point.t === b[i].t
  && point.lat === b[i].lat && point.lon === b[i].lon);

// Each aircraft with its trail; an unchanged trail stays the same array, so that nothing is
// worked out again for it.
export function withTrails(items, store) {
  return items.map((item) => {
    const trail = attachedTrail(store.get(item.hex), item);
    return { ...item, trail: item.trail && sameTrail(item.trail, trail) ? item.trail : trail };
  });
}

// How far a thin trail may turn before it needs another point between two received ones.
const THIN_TURN = (8 * Math.PI) / 180;

// Keeps every received point, and of the estimated ones only those that show a bend: there
// can be hundreds of online trails, and each point is drawn anew in every frame.
export function thinPath(path) {
  if (path.length < 3) return path;
  const shrink = Math.cos((path[0].lat * Math.PI) / 180);
  const course = (a, b) => Math.atan2((b.lon - a.lon) * shrink, b.lat - a.lat);
  const kept = [path[0]];
  let heading = course(path[0], path[1]);
  for (let i = 1; i < path.length - 1; i += 1) {
    const next = course(path[i], path[i + 1]);
    const turn = Math.abs(Math.atan2(Math.sin(next - heading), Math.cos(next - heading)));
    if (path[i].estimated && turn < THIN_TURN) continue;
    kept.push(path[i]);
    heading = next;
  }
  kept.push(path[path.length - 1]);
  return kept;
}

const paths = new WeakMap();

// The drawn path of a trail, smoothed as own trails are.
export function smoothed(trail) {
  if (!paths.has(trail)) paths.set(trail, thinPath(smoothPath(trail)));
  return paths.get(trail);
}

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

// The requests that may still be made until the next block, shown where there is no problem
// to report; empty when the answer says nothing about them.
export function onlineQuota({ state, quota } = {}, locale) {
  const { limit, left, resets } = quota ?? {};
  if (state === 'off' || !Number.isFinite(limit) || !Number.isFinite(left)) return '';
  const until = Number.isNaN(Date.parse(resets)) ? '' : ` until ${formatClock(resets, locale)}`;
  return `${left} of ${limit} calls left${until}`;
}
