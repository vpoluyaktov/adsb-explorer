// Pure logic for the UI: no DOM access.

import { registrationOf } from './types.js';

export const UNKNOWN = '–';
export const TRAIL_MAX_AGE_S = 600;
export const TRAIL_MAX_POINTS = 600;

const EARTH_RADIUS_NM = 6371008.8 / 1852;
const EMERGENCIES = {
  hijack: 'hijack',
  radio_failure: 'radio failure',
  general: 'general emergency',
};

const radians = (degrees) => (degrees * Math.PI) / 180;
const known = (value) => value !== undefined && value !== null && value !== '';
const format = (value, render) => (known(value) ? render(value) : UNKNOWN);

export function hasPosition(item) {
  return known(item.lat) && known(item.lon);
}

// Great-circle distance in nautical miles, or undefined if either position is unknown.
export function distanceNm(from, to) {
  if (!from || !hasPosition(from) || !hasPosition(to)) return undefined;
  const h = Math.sin(radians(to.lat - from.lat) / 2) ** 2
    + Math.cos(radians(from.lat)) * Math.cos(radians(to.lat))
    * Math.sin(radians(to.lon - from.lon) / 2) ** 2;
  return 2 * EARTH_RADIUS_NM * Math.asin(Math.min(1, Math.sqrt(h)));
}

// Initial bearing in degrees [0, 360), or undefined if either position is unknown.
export function bearingDeg(from, to) {
  if (!from || !hasPosition(from) || !hasPosition(to)) return undefined;
  const dLon = radians(to.lon - from.lon);
  const y = Math.sin(dLon) * Math.cos(radians(to.lat));
  const x = Math.cos(radians(from.lat)) * Math.sin(radians(to.lat))
    - Math.sin(radians(from.lat)) * Math.cos(radians(to.lat)) * Math.cos(dLon);
  return ((Math.atan2(y, x) * 180) / Math.PI + 360) % 360;
}

export const label = (item) => item.flight || registrationOf(item) || item.hex;
export const emergencyMeaning = (item) => EMERGENCIES[item.emergency];

export function formatAltitude(item) {
  if (item.on_ground) return 'ground';
  return format(item.altitude, (v) => `${v} ft`);
}

export const formatSpeed = (v) => format(v, (n) => `${Math.round(n)} kt`);
export const formatDegrees = (v) => format(v, (n) => `${Math.round(n) % 360}°`);
export const formatVertRate = (v) => format(v, (n) => `${n > 0 ? '+' : ''}${n} ft/min`);
// Vertical speed for the cards, to the nearest 50 ft/min, with the words read out for it.
// Undefined on the ground or when unknown.
export function climb({ vert_rate: rate, on_ground: onGround }) {
  if (onGround || !Number.isFinite(rate)) return undefined;
  if (Math.abs(rate) < 100) return { text: 'level', spoken: 'level' };
  const feet = Math.round(Math.abs(rate) / 50) * 50;
  const up = rate > 0;
  return {
    text: `${up ? '↑' : '↓'} ${feet} fpm`,
    spoken: `${up ? 'climbing' : 'descending'} ${feet} feet per minute`,
  };
}
export const formatDistance = (v) => format(v, (n) => `${n.toFixed(1)} nm`);
export const formatSignal = (v) => format(v, (n) => `${n.toFixed(1)} dBFS`);
export const formatSeen = (v) => format(v, (n) => `${Math.round(n)} s ago`);
export const formatText = (v) => format(v, String);
export const formatPosition = (item) => (
  hasPosition(item) ? `${item.lat.toFixed(4)}, ${item.lon.toFixed(4)}` : UNKNOWN
);

const SORT_VALUES = {
  callsign: (item) => label(item),
  altitude: (item) => (item.on_ground ? 0 : item.altitude),
  speed: (item) => item.speed,
  distance: (item, location) => distanceNm(location, item),
  squawk: (item) => item.squawk,
  seen: (item) => item.seen,
};

export function defaultSort(location) {
  return { key: location ? 'distance' : 'callsign', direction: 1 };
}

export function toggleSort(current, key) {
  return { key, direction: current.key === key ? -current.direction : 1 };
}

// Emergencies come first; unknown values come last in either direction.
export function sortAircraft(aircraft, sort, location) {
  const value = SORT_VALUES[sort.key];
  const compare = (a, b) => {
    const pinned = Boolean(b.emergency) - Boolean(a.emergency);
    if (pinned) return pinned;
    const x = value(a, location);
    const y = value(b, location);
    if (known(x) !== known(y)) return known(x) ? -1 : 1;
    if (known(x) && x !== y) return (x < y ? -1 : 1) * sort.direction;
    return a.hex.localeCompare(b.hex);
  };
  return [...aircraft].sort(compare);
}

// Appends a point if the position changed.
function addPoint(points, point) {
  const last = points[points.length - 1];
  if (last && last.lat === point.lat && last.lon === point.lon) return;
  points.push(point);
  if (points.length > TRAIL_MAX_POINTS) points.shift();
}

export function pruneTrails(trails, now, maxAge = TRAIL_MAX_AGE_S) {
  for (const [hex, points] of trails) {
    const recent = points.filter((point) => now - point.t <= maxAge);
    if (recent.length === 0) trails.delete(hex);
    else trails.set(hex, recent);
  }
}

const MIN_FIT_RADIUS_NM = 5;

// The radius the map should show for a record distance; undefined without a record.
export function fitRadiusNm(farthestNm) {
  if (!(farthestNm > 0)) return undefined;
  return Math.max(MIN_FIT_RADIUS_NM, farthestNm);
}

// [[south, west], [north, east]] of the circle of radiusNm around center.
export function circleBounds(center, radiusNm) {
  const angle = radiusNm / EARTH_RADIUS_NM;
  const dLat = (angle * 180) / Math.PI;
  const ratio = Math.min(1, Math.sin(angle) / Math.cos(radians(center.lat)));
  const dLon = (Math.asin(ratio) * 180) / Math.PI;
  return [[center.lat - dLat, center.lon - dLon], [center.lat + dLat, center.lon + dLon]];
}

// Only aircraft currently on the map show a trail; the rest stay stored.
export function visibleTrails(trails, aircraft) {
  return new Map(aircraft
    .filter((item) => hasPosition(item) && trails.has(item.hex))
    .map((item) => [item.hex, trails.get(item.hex)]));
}

// trails is a Map of hex to points; now is Unix seconds.
export function extendTrails(trails, aircraft, now, maxAge) {
  for (const item of aircraft) {
    if (!hasPosition(item)) continue;
    if (!trails.has(item.hex)) trails.set(item.hex, []);
    // When the position was received, in whole seconds, as the server stamps it.
    const t = Math.floor(now - (item.seen_pos ?? 0));
    const point = { t, lat: item.lat, lon: item.lon };
    const alt = item.on_ground ? 0 : item.altitude;
    if (known(alt)) point.alt = alt;
    // The server decides whether the heading is current; item.track can be old.
    if (known(item.current_track)) point.track = item.current_track;
    addPoint(trails.get(item.hex), point);
  }
  pruneTrails(trails, now, maxAge);
}

// Combines the server's trails with points received while they were loading.
export function mergeTrails(loaded, local, now, maxAge) {
  const merged = new Map(Object.entries(loaded).map(([hex, points]) => [hex, [...points]]));
  for (const [hex, points] of local) {
    if (!merged.has(hex)) merged.set(hex, []);
    const target = merged.get(hex);
    for (const point of points) {
      if (target.length === 0 || point.t > target[target.length - 1].t) addPoint(target, point);
    }
  }
  pruneTrails(merged, now, maxAge);
  return merged;
}

// The hex to show after the aircraft or the layout changed; undefined for none. list is
// sorted as displayed; fresh is false while missing aircraft may only be unreported. The
// desktop always has a selection, the phone only replaces one whose aircraft has gone.
// Without a list (listless) only the user selects.
export function nextSelection(selected, list, { phone, fresh, listless = false }) {
  if (listless) return selected;
  if (selected && (!fresh || list.some((item) => item.hex === selected))) return selected;
  if (phone && !selected) return undefined;
  return list[0]?.hex;
}
