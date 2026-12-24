// How a message is shown: kind names, the tinted parts of its hex, signal and time. No DOM
// access.

// [kind, name on screen], in the order of the filter.
export const KINDS = [
  ['position', 'Position'], ['velocity', 'Speed'], ['identification', 'Callsign'],
  ['altitude', 'Altitude'], ['squawk', 'Squawk'], ['all_call', 'Hello'],
  ['status', 'Status'], ['air_to_air', 'Air-to-air'], ['other', 'Other'],
];
const NAMES = new Map(KINDS);

export const kindKey = (kind) => (NAMES.has(kind) ? kind : 'other');
export const kindName = (kind) => NAMES.get(kindKey(kind));

export const countOf = (counts, kind) => counts?.[kind] ?? 0;
// Each kind's share of the busiest one, for the small bars.
export function countShares(counts) {
  const most = Math.max(1, ...KINDS.map(([kind]) => countOf(counts, kind)));
  return Object.fromEntries(KINDS.map(([kind]) => [kind, countOf(counts, kind) / most]));
}

// Formats whose address is sent in the clear. In the others it is mixed into the checksum.
const PLAIN_ADDRESS = new Set([11, 17, 18]);

// The hex split into {part, text}: 'format' (the first 8 bits), 'address', 'data' and
// 'checksum' (the last 24 bits).
export function splitHex(hex, df) {
  const head = PLAIN_ADDRESS.has(df) ? 8 : 2;
  const tail = Math.max(head, hex.length - 6);
  return [
    ['format', hex.slice(0, 2)], ['address', hex.slice(2, head)],
    ['data', hex.slice(head, tail)], ['checksum', hex.slice(tail)],
  ].filter(([, text]) => text).map(([part, text]) => ({ part, text }));
}

export const PART_NAMES = {
  format: 'Type of message', address: 'Aircraft address', data: 'Content', checksum: 'Check digits',
};
export const partName = (part, df) => (
  part === 'checksum' && !PLAIN_ADDRESS.has(df) ? 'Check digits and address' : PART_NAMES[part]
);

// 1 to 4 bars for a level in dBFS; 0 when unknown.
export function signalBars(rssi) {
  if (!Number.isFinite(rssi)) return 0;
  if (rssi > -12) return 4;
  if (rssi > -20) return 3;
  return rssi > -28 ? 2 : 1;
}

export function timeText(t) {
  const date = new Date(t * 1000);
  const two = (n) => String(n).padStart(2, '0');
  return `${two(date.getHours())}:${two(date.getMinutes())}:${two(date.getSeconds())}`;
}

// The name of the sender: the callsign the feed knows, else the address.
export function senderName(message, callsigns) {
  if (!message.icao) return 'Unknown';
  return callsigns.get(message.icao) || message.icao.toUpperCase();
}

// The server marks a message that declares an emergency.
export const isEmergency = (message) => Boolean(message.emergency);

export const rateText = (perSecond) => (
  Number.isFinite(perSecond) ? String(Math.round(perSecond)) : '–'
);
