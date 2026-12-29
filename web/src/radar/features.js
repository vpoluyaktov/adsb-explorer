// The radar's other rules: altitude filter, history dots, direction line, compass, airspace
// labels and layers. No DOM access.

import { headingOf } from '../direction.js';

export const HISTORY_DOTS = 5;
const HISTORY_SPACING_S = 5;
export const LINE_MINUTES = [0, 1, 2];
export const STALE_MAP_DAYS = 56;

export const LAYERS = [
  ['bcd', 'Class B / C / D', true], ['e', 'Class E', false], ['special', 'Special use', true],
  ['airports', 'Airports and runways', true], ['approach', 'Approach lines', true],
  ['fixes', 'Fixes', false], ['navaids', 'Navaids', true],
  ['airways', 'Airways', false], ['artcc', 'Center boundary', false], ['rings', 'Range rings', true],
];

export const KIND_LAYERS = {
  B: 'bcd', C: 'bcd', D: 'bcd', 'MODE-C': 'bcd', E: 'e', R: 'special', P: 'special', MOA: 'special', W: 'special', A: 'special', NSA: 'special', ARTCC: 'artcc',
};
export const layerOf = (kind) => KIND_LAYERS[kind];

// stored is the JSON kept on the device; unknown or damaged entries fall back.
export function parseLayers(stored) {
  let saved = {};
  try {
    saved = JSON.parse(stored) || {};
  } catch {
    saved = {};
  }
  return Object.fromEntries(LAYERS.map(([key, , on]) => [key, typeof saved[key] === 'boolean' ? saved[key] : on]));
}

export function parseLine(value) {
  const number = value === null || value === undefined ? 1 : Number(value);
  return LINE_MINUTES.includes(number) ? number : 1;
}

// A bound of the altitude filter in hundreds of feet, or null for none.
export function parseBound(value) {
  if (value === null || value === undefined || String(value).trim() === '') return null;
  const number = Math.round(Number(value));
  return Number.isFinite(number) && number >= 0 && number <= 999 ? number : null;
}

export const filterActive = ({ low, high }) => low !== null || high !== null;

export function passesFilter(item, { low, high }, selected) {
  if (item.hex === selected || item.emergency) return true;
  const altitude = item.on_ground ? 0 : item.altitude;
  if (altitude === undefined || altitude === null) return true;
  // As the data block shows it, so that a shown "120" passes a bound of 120.
  const hundreds = Math.round(altitude / 100);
  return (low === null || hundreds >= low) && (high === null || hundreds <= high);
}

export const filterText = ({ low, high }) => {
  const field = (value) => (value === null ? '---' : String(value).padStart(3, '0'));
  return `ALT ${field(low)}–${field(high)}`;
};

// Received positions before the newest, about 5 s apart, newest first.
export function historyDots(points) {
  const dots = [];
  if (!points?.length) return dots;
  let { t } = points[points.length - 1];
  for (let i = points.length - 2; i >= 0 && dots.length < HISTORY_DOTS; i -= 1) {
    // Times are whole seconds, so allow one short.
    if (points[i].t <= t - (HISTORY_SPACING_S - 1)) {
      dots.push(points[i]);
      ({ t } = points[i]);
    }
  }
  return dots;
}

// Where the target will be after minutes on its present track and speed, as an offset from
// it in nm [east, north]; undefined when either is unknown.
export function directionOffset(item, minutes) {
  const heading = headingOf(item);
  if (!minutes || !Number.isFinite(heading) || !(item.speed > 0)) return undefined;
  const nm = (item.speed * minutes) / 60;
  const radians = (heading * Math.PI) / 180;
  return [nm * Math.sin(radians), nm * Math.cos(radians)];
}

// Compass ticks every 5 degrees. magVar is degrees east positive: magnetic north lies that
// far clockwise of true north on the screen.
export function compass(magVar) {
  const magnetic = Number.isFinite(magVar);
  const offset = magnetic ? magVar : 0;
  return {
    reference: magnetic ? 'MAG' : 'TRUE',
    ticks: Array.from({ length: 72 }, (_, i) => {
      const bearing = i * 5;
      return {
        angle: (((bearing + offset) % 360) + 360) % 360,
        label: bearing % 10 ? '' : String(bearing || 360).padStart(3, '0'),
      };
    }),
  };
}

// Where a ray at angle (compass degrees) from the middle of rect leaves it.
export function edgePoint(rect, angle) {
  const radians = (angle * Math.PI) / 180;
  const [dx, dy] = [Math.sin(radians), -Math.cos(radians)];
  const half = [(rect.right - rect.left) / 2, (rect.bottom - rect.top) / 2];
  const reach = Math.min(half[0] / Math.abs(dx), half[1] / Math.abs(dy));
  return {
    x: rect.left + half[0] + dx * reach, y: rect.top + half[1] + dy * reach, dx, dy,
  };
}

// "100/30" is ceiling over floor in hundreds of feet. Empty when neither is known.
export function altitudeLabel(area) {
  const field = (value, ref) => {
    if (ref === 'UNL') return 'UNL';
    if (ref === 'SFC' && !value) return 'SFC';
    return Number.isFinite(value) ? String(Math.round(value / 100)) : '';
  };
  const [ceiling, floor] = [field(area.ceiling, area.ceiling_ref), field(area.floor, area.floor_ref)];
  return ceiling || floor ? `${ceiling || '---'}/${floor || '---'}` : '';
}

// A point inside the area for its label, clear of holes: the middle of the widest stretch
// inside along a horizontal line. rings are lists of [x, y].
export function labelPoint(rings) {
  let low = Infinity;
  let high = -Infinity;
  for (const ring of rings) {
    for (const [, y] of ring) {
      low = Math.min(low, y);
      high = Math.max(high, y);
    }
  }
  let best;
  for (const share of [0.5, 0.7, 0.3]) {
    const y = low + (high - low) * share;
    const crossings = [];
    for (const ring of rings) {
      for (let i = 1; i < ring.length; i += 1) {
        const [[x1, y1], [x2, y2]] = [ring[i - 1], ring[i]];
        if ((y1 > y) !== (y2 > y)) crossings.push(x1 + ((y - y1) / (y2 - y1)) * (x2 - x1));
      }
    }
    crossings.sort((a, b) => a - b);
    for (let i = 1; i < crossings.length; i += 2) {
      const width = crossings[i] - crossings[i - 1];
      if (!best || width > best.width * 1.2) {
        best = { point: [(crossings[i] + crossings[i - 1]) / 2, y], width };
      }
    }
  }
  return best;
}

export function mapAgeDays(fetchedAt, now) {
  return Number.isFinite(fetchedAt) ? Math.max(0, Math.floor((now / 1000 - fetchedAt) / 86400)) : undefined;
}
