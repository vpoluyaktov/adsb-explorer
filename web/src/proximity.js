// Which aircraft are close to each other. No DOM access.
import { distanceNm, hasPosition, label } from './lib.js';

export const DISTANCES_NM = [0.5, 1, 2, 3, 5, 10];
export const HEIGHTS_FT = [500, 1000, 2000];
export const DEFAULTS = Object.freeze({ on: true, nm: 3, feet: 1000 });
export const PROXIMITY_COLOR = '#ff7a00';

// A pair ends only above this multiple of either limit, so that it does not flicker.
const END_FACTOR = 1.1;
const MAX_POSITION_AGE_S = 15;
const NM_PER_DEGREE = 60.04;

// The stored settings; anything damaged falls back to its default.
export function parseSettings(text) {
  let stored;
  try {
    stored = JSON.parse(text);
  } catch (err) {
    console.warn('reading the proximity settings failed:', err);
  }
  const { on, nm, feet } = stored ?? {};
  return {
    on: on !== false,
    nm: DISTANCES_NM.includes(nm) ? nm : DEFAULTS.nm,
    feet: HEIGHTS_FT.includes(feet) ? feet : DEFAULTS.feet,
  };
}

const known = Number.isFinite;

const eligible = (item) => !item.on_ground && known(item.altitude) && hasPosition(item)
  && (item.seen_pos ?? 0) <= MAX_POSITION_AGE_S;

// Where the aircraft is now, from where it was seen_pos seconds ago.
export function carriedForward(item) {
  const { lat, lon, speed, track, seen_pos: age = 0 } = item;
  if (!known(speed) || !known(track) || !(age > 0)) return { lat, lon };
  const degrees = (speed * age) / 3600 / NM_PER_DEGREE;
  const angle = (track * Math.PI) / 180;
  const east = (degrees * Math.sin(angle)) / Math.max(0.01, Math.cos((lat * Math.PI) / 180));
  return {
    lat: lat + degrees * Math.cos(angle),
    lon: ((lon + east + 540) % 360) - 180,
  };
}

export const pairKey = (a, b) => (a < b ? `${a}|${b}` : `${b}|${a}`);

// The close pairs of one snapshot, closest first. previous holds the keys of the pairs of
// the snapshot before, which end later than they start.
export function closePairs(aircraft, settings, previous = new Set()) {
  if (!settings.on) return [];
  const unique = new Map();
  for (const item of aircraft) {
    if (eligible(item)) unique.set(item.hex, item);
  }
  // South to north, so that only neighbours in latitude are compared.
  const sorted = [...unique.values()]
    .map((item) => ({ item, at: carriedForward(item) }))
    .sort((a, b) => a.at.lat - b.at.lat);
  const reach = (settings.nm * END_FACTOR) / 59;
  const pairs = [];
  for (let i = 0; i < sorted.length; i += 1) {
    for (let j = i + 1; j < sorted.length && sorted[j].at.lat - sorted[i].at.lat <= reach; j += 1) {
      const [a, b] = [sorted[i], sorted[j]].sort((x, y) => (x.item.hex < y.item.hex ? -1 : 1));
      const key = pairKey(a.item.hex, b.item.hex);
      const feet = Math.abs(a.item.altitude - b.item.altitude);
      const nm = distanceNm(a.at, b.at);
      const close = previous.has(key)
        ? nm <= settings.nm * END_FACTOR && feet <= settings.feet * END_FACTOR
        : nm < settings.nm && feet < settings.feet;
      if (close) {
        pairs.push({
          key, a: a.item, b: b.item, nm, feet,
        });
      }
    }
  }
  return pairs.sort((x, y) => x.nm - y.nm || x.feet - y.feet);
}

// The distance of every marked aircraft to the closest one it is paired with.
export function nearestByHex(pairs) {
  const nearest = new Map();
  for (const { a, b, nm } of pairs) {
    for (const { hex } of [a, b]) {
      if (!nearest.has(hex)) nearest.set(hex, nm);
    }
  }
  return nearest;
}

export const gapText = ({ nm, feet }) => `${nm.toFixed(1)} nm · ${Math.round(feet / 100) * 100} ft`;

export function noticeText(pairs) {
  if (!pairs.length) return '';
  const [first] = pairs;
  const more = pairs.length > 1 ? ` +${pairs.length - 1}` : '';
  return `${label(first.a)} and ${label(first.b)} close: ${first.nm.toFixed(1)}\u00a0nm, `
    + `${Math.round(first.feet / 100) * 100}\u00a0ft${more}`;
}

// Where the gap label of a pair goes on screen, as the middle of its top edge: at the middle
// of the line, or below both aircraft where the line is too short to hold it. Writes into out.
export function gapAnchor(a, b, out = {}) {
  const short = Math.hypot(a.x - b.x, a.y - b.y) < 90;
  out.x = (a.x + b.x) / 2;
  out.y = short ? Math.max(a.y, b.y) + 20 : (a.y + b.y) / 2 + 4;
  return out;
}

// Keeps a label centered at x whole on a picture of this width, while its place is on it.
export function keepWithin(x, width, total) {
  if (x < 0 || x > total) return x;
  return Math.min(Math.max(x, width / 2 + 4), total - width / 2 - 4);
}
