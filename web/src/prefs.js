// Choices remembered on this device. Storage can be unavailable, for example in private mode.
import { RANGE } from './radar/projection.js';

export const EXAGGERATION = { min: 1, max: 10, initial: 3 };

// How far from the receiver online aircraft are shown, in nautical miles.
export const ONLINE_AREA = {
  min: 5, max: 100, step: 5, initial: 100,
};

export function parseArea(value) {
  const number = Number(value);
  const {
    min, max, step, initial,
  } = ONLINE_AREA;
  return number >= min && number <= max && number % step === 0 ? number : initial;
}

export const MODES = ['2d', '3d', 'radar', 'raw'];

export const parseMode = (value) => (MODES.includes(value) ? value : '2d');

// The street map is shown unless it was switched off.
export const parseTiles = (value) => value !== 'off';

// Which 3D trails get a curtain. 'on' is how an earlier version stored showing all.
export const CURTAINS = ['off', 'selected', 'all'];

export function parseCurtain(value) {
  if (value === 'on') return 'all';
  return CURTAINS.includes(value) ? value : 'off';
}

export function parseExaggeration(value) {
  const number = Math.round(Number(value));
  const { min, max, initial } = EXAGGERATION;
  return number >= min && number <= max ? number : initial;
}

export function load(key) {
  try {
    return window.localStorage.getItem(`adsb.${key}`);
  } catch (err) {
    console.warn('reading a preference failed:', err);
    return null;
  }
}

export function save(key, value) {
  try {
    window.localStorage.setItem(`adsb.${key}`, value);
  } catch (err) {
    console.warn('saving a preference failed:', err);
  }
}

export function remove(key) {
  try {
    window.localStorage.removeItem(`adsb.${key}`);
  } catch (err) {
    console.warn('removing a preference failed:', err);
  }
}

// What each map remembers of its view, with the values it accepts.
const LAT = [-85.06, 85.06];
const LON = [-180, 180];
const VIEW_FIELDS = {
  '2d': { lat: LAT, lon: LON, zoom: [0, 19] },
  // shift: how far in pixels the camera's middle is below the screen's.
  '3d': {
    lat: LAT, lon: LON, zoom: [0, 22], pitch: [0, 75], bearing: [-180, 180], shift: [-5000, 5000],
  },
  // e and n: nautical miles from the receiver.
  radar: { e: [-1000, 1000], n: [-1000, 1000], range: [RANGE.min, RANGE.max] },
};

// The saved view of a map ('2d', '3d' or 'radar'), or undefined unless all of it is sound.
export function parseView(name, text) {
  let value;
  try {
    value = JSON.parse(text);
  } catch {
    // A damaged value means the normal view.
    return undefined;
  }
  const fields = Object.entries(VIEW_FIELDS[name]);
  const sound = fields.every(([field, [min, max]]) => Number.isFinite(value?.[field])
    && value[field] >= min && value[field] <= max);
  return sound ? Object.fromEntries(fields.map(([field]) => [field, value[field]])) : undefined;
}

export const loadView = (name) => parseView(name, load(`view.${name}`));
export const saveView = (name, view) => save(`view.${name}`, JSON.stringify(view));
export const forgetView = (name) => remove(`view.${name}`);

// Calls flush when the page is hidden or left; returns how to stop.
export function onLeave(flush) {
  const hidden = () => { if (document.hidden) flush(); };
  window.addEventListener('pagehide', flush);
  document.addEventListener('visibilitychange', hidden);
  return () => {
    window.removeEventListener('pagehide', flush);
    document.removeEventListener('visibilitychange', hidden);
  };
}
