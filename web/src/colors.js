// One color per aircraft. No yellows, pale greens or grays, and nothing near the emergency
// red. Each has a contrast of at least 3:1 against the light grounds; on dark ones the
// white outlines and casings carry it.
export const PALETTE = [
  '#006cfc', '#2a9000', '#303c9c', '#663606', '#00849c',
  '#8a24fc', '#004272', '#005448', '#00601e', '#0000ea', '#c24e00',
];
export const EMERGENCY_COLOR = '#e5132d';
// Online aircraft have no color of their own: one magenta for all, which no own aircraft gets.
export const ONLINE_COLOR = '#c5169a';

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

// Returns a new Map of hex to color. present lists the aircraft of the current snapshot,
// kept those that still have trail data; only they keep an earlier color.
export function assignColors(previous, present, kept) {
  const colors = new Map();
  for (const hex of [...present, ...kept]) {
    if (previous.has(hex)) colors.set(hex, previous.get(hex));
  }
  const taken = new Set(present.map((hex) => colors.get(hex)).filter(Boolean));
  // Lost aircraft may return, so their colors are avoided while there are others.
  const reserved = new Set(colors.values());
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
  return colors;
}

// The color to draw an aircraft in, everywhere.
export function colorOf(colors, item) {
  if (item.emergency) return EMERGENCY_COLOR;
  return item.online ? ONLINE_COLOR : colors?.get(item.hex) ?? preferred(item.hex);
}
