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

// The parts of a message, each with the fields that start in it.
export function fieldGroups(hex, df, fields = []) {
  let end = 0;
  return splitHex(hex, df).map(({ part, text }) => {
    const start = end;
    end += text.length * 4;
    return { part, text, fields: fields.filter(({ bits }) => bits[0] > start && bits[0] <= end) };
  });
}

export const bitsOf = (hex) => Array.from(hex, (c) => parseInt(c, 16).toString(2).padStart(4, '0'))
  .join('');

// How many colors the fields of the content take turns with.
export const FIELD_COLORS = 5;

// The bits of the content, cut at its fields; what no field covers has no color. colors
// gives each field's color by its first bit.
export function contentBits(hex, df, fields) {
  const groups = fieldGroups(hex, df, fields);
  const index = groups.findIndex((group) => group.part === 'data');
  const segments = [];
  const colors = new Map();
  if (index < 0) return { segments, colors };
  const start = groups.slice(0, index).reduce((sum, group) => sum + group.text.length * 4, 0);
  const end = start + groups[index].text.length * 4;
  const all = bitsOf(hex);
  // The next bit to place, counted from 1.
  let at = start + 1;
  const push = (to, color) => {
    if (to < at) return;
    segments.push({ from: at, bits: all.slice(at - 1, to), color });
    at = to + 1;
  };
  for (const { bits: [from, to] } of [...groups[index].fields].sort((a, b) => a.bits[0] - b.bits[0])) {
    push(from - 1);
    if (Math.min(to, end) >= at) {
      const color = colors.size % FIELD_COLORS;
      colors.set(from, color);
      push(Math.min(to, end), color);
    }
  }
  push(end);
  return { segments, colors };
}
