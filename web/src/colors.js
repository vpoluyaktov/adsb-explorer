// One color per aircraft. No yellows, pale greens or grays, and nothing near the emergency
// red. Each has a contrast of at least 3:1 against the light grounds; on dark ones the
// white outlines and casings carry it.
export const PALETTE = [
  '#006cfc', '#2a9000', '#303c9c', '#663606', '#00849c',
  '#8a24fc', '#004272', '#005448', '#00601e', '#0000ea', '#c24e00',
  '#c5169a', '#6e0a5e', '#9e58b0',
];
export const EMERGENCY_COLOR = '#e5132d';

export function hashHex(hex) {
  let hash = 0x811c9dc5;
  for (let i = 0; i < hex.length; i += 1) {
    hash = Math.imul(hash ^ hex.charCodeAt(i), 0x01000193) >>> 0;
  }
  return hash;
}

const preferred = (hex) => PALETTE[hashHex(hex) % PALETTE.length];

// The first color from the preferred one on that is in neither set of taken colors; failing
// that, none of the present ones; failing that too, the preferred one.
function freeColor(hex, present, kept) {
  const start = hashHex(hex) % PALETTE.length;
  const order = PALETTE.map((_, i) => PALETTE[(start + i) % PALETTE.length]);
  return order.find((color) => !present.has(color) && !kept.has(color))
    ?? order.find((color) => !present.has(color))
    ?? order[0];
}

// The color used least so far, from the preferred one on.
function rarestColor(hex, colors) {
  const uses = new Map(PALETTE.map((color) => [color, 0]));
  for (const color of colors.values()) uses.set(color, uses.get(color) + 1);
  const start = hashHex(hex) % PALETTE.length;
  return PALETTE.map((_, i) => PALETTE[(start + i) % PALETTE.length])
    .reduce((best, color) => (uses.get(color) < uses.get(best) ? color : best));
}

const sameColors = (a, b) => a.size === b.size
  && [...a].every(([hex, color]) => b.get(hex) === color);

// Returns a Map of hex to color, the previous one itself if nothing changes. present lists the
// own aircraft of the current snapshot, kept those that still have own trail data, online the
// ones known from the online service. All of them keep an earlier color, so that an aircraft
// keeps its color when it changes between own and online. Own ones are kept apart from each
// other first; online ones take the color used least.
export function assignColors(previous, present, kept, online = []) {
  const colors = new Map();
  for (const hex of [...present, ...kept, ...online]) {
    if (previous.has(hex)) colors.set(hex, previous.get(hex));
  }
  const taken = new Set(present.map((hex) => colors.get(hex)).filter(Boolean));
  // Lost aircraft may return, so their colors are avoided while there are others.
  const reserved = new Set([...present, ...kept].map((hex) => colors.get(hex)).filter(Boolean));
  // Sorted, so that a reload usually resolves collisions the same way.
  for (const hex of present.filter((item) => !colors.has(item)).sort()) {
    const color = freeColor(hex, taken, reserved);
    taken.add(color);
    colors.set(hex, color);
  }
  // A trail can be of an aircraft this page never heard, and it has a color to itself too.
  for (const hex of kept.filter((item) => !colors.has(item)).sort()) {
    const color = freeColor(hex, taken, reserved);
    reserved.add(color);
    colors.set(hex, color);
  }
  for (const hex of online.filter((item) => !colors.has(item)).sort()) {
    colors.set(hex, rarestColor(hex, colors));
  }
  return sameColors(previous, colors) ? previous : colors;
}

// The color to draw an aircraft in, everywhere.
export function colorOf(colors, item) {
  if (item.emergency) return EMERGENCY_COLOR;
  return colors?.get(item.hex) ?? preferred(item.hex);
}
