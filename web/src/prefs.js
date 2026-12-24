// Choices remembered on this device. Storage can be unavailable, for example in private mode.
export const EXAGGERATION = { min: 1, max: 10, initial: 3 };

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
