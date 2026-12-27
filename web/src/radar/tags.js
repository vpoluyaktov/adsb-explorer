// What a target on the radar shows: symbol and data block. No DOM access.

import { registrationOf } from '../types.js';

export const ALTERNATE_MS = 4000;
// Without a position for this long a target is dimmed.
export const DIM_AFTER_S = 15;

export const EMERGENCY_CODES = { general: 'EM', radio_failure: 'RF', hijack: 'HJ' };
const VFR_SQUAWK = '1200';

export const emergencyCode = (item) => (
  item.emergency ? EMERGENCY_CODES[item.emergency] || 'EM' : ''
);

export function altitudeField(item) {
  if (item.on_ground) return 'GND';
  if (item.altitude === undefined || item.altitude === null) return 'XXX';
  const hundreds = Math.round(item.altitude / 100);
  return hundreds < 0 ? `-${String(-hundreds).padStart(2, '0')}` : String(hundreds).padStart(3, '0');
}

export function speedField(item) {
  if (item.speed === undefined || item.speed === null) return 'XX';
  return String(Math.round(item.speed / 10)).padStart(2, '0');
}

export const alternatePhase = (now) => Math.floor(now / ALTERNATE_MS) % 2;

// The lines of the data block. In the second phase the type, when known, replaces the speed.
export function tagLines(item, {
  selected = false, type = '', phase = 0, near = false,
} = {}) {
  const data = `${altitudeField(item)} ${phase && type ? type : speedField(item)}`;
  const code = emergencyCode(item);
  if (item.squawk === VFR_SQUAWK && !selected && !code && !near) return [data];
  // CA marks an aircraft close to another, after the emergency code.
  // The radar writes a registration without its dash.
  const own = item.flight || registrationOf(item)?.replaceAll('-', '') || item.hex;
  const name = [own, code, near ? 'CA' : ''].filter(Boolean).join(' ');
  return [name, data];
}

// The columns that the dot of an own aircraft takes before the first line.
export const DOT_COLUMNS = 1.5;

// The widest the block gets in either phase, so that alternating does not move it.
export function tagColumns(item, options) {
  const dot = options?.own ? DOT_COLUMNS : 0;
  return Math.max(...[0, 1].flatMap((phase) => tagLines(item, { ...options, phase })
    .map((line, i) => line.length + (i ? 0 : dot))));
}

export function targetSymbol(item, selected) {
  if (selected) return 'square';
  if (item.squawk === VFR_SQUAWK) return 'V';
  return item.squawk ? '*' : '+';
}

export const isDimmed = (item) => item.seen_pos > DIM_AFTER_S;
