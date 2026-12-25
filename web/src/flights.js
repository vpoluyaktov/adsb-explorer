// Pure logic of the flight history: the search request, what a flight shows, and the ends of
// its track. No DOM access.
import { emergencyMeaning, formatDistance, UNKNOWN } from './lib.js';
import { dayIn } from './zone.js';

export const PAGE_SIZE = 50;
export const RANGES = [['all', 'All'], ['today', 'Today'], ['7d', '7 days'], ['custom', 'Custom']];

export const emptyFilters = () => ({
  q: '', range: 'all', from: '', to: '', minAlt: '', maxAlt: '', minNm: '', emergency: false,
});

// Midnight of a day in this device's time zone, offset by whole days.
const midnight = (year, month, day) => new Date(year, month - 1, day);

function parseDay(text, offset = 0) {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(text || '');
  return match ? midnight(Number(match[1]), Number(match[2]), Number(match[3]) + offset) : undefined;
}

// Plain days, which the server reads in its own zone, the receiver's.
function dayBounds({ range, from, to }, now, zone) {
  if (range === 'today') return { from: dayIn(now, zone) };
  if (range === '7d') return { from: dayIn(now, zone, -6) };
  if (range !== 'custom') return {};
  return Object.fromEntries(Object.entries({ from, to }).filter(([, day]) => parseDay(day)));
}

// The period asked for, both ends inclusive: days of the receiver's zone, or, when that is not
// known, the instants at which this device's days begin and end.
export function rangeBounds({ range, from, to }, now = new Date(), zone = undefined) {
  if (zone) return dayBounds({ range, from, to }, now, zone);
  const today = (offset) => midnight(now.getFullYear(), now.getMonth() + 1, now.getDate() + offset);
  if (range === 'today') return { from: today(0).toISOString() };
  if (range === '7d') return { from: today(-6).toISOString() };
  if (range !== 'custom') return {};
  const bounds = {};
  const start = parseDay(from);
  const end = parseDay(to, 1);
  if (start) bounds.from = start.toISOString();
  if (end) bounds.to = new Date(end.getTime() - 1000).toISOString();
  return bounds;
}

// A number input gives a number, or an empty string.
const number = (value) => {
  if (value === '' || value === null || value === undefined) return undefined;
  const parsed = Number(value);
  return Number.isFinite(parsed) ? parsed : undefined;
};

// Why these filters cannot match anything, or an empty string.
export function filterError(filters) {
  const [low, high] = [number(filters.minAlt), number(filters.maxAlt)];
  if (low !== undefined && high !== undefined && low > high) {
    return 'The lowest altitude is above the highest.';
  }
  if (filters.range === 'custom' && filters.from && filters.to && filters.from > filters.to) {
    return 'The first day is after the last.';
  }
  return '';
}

// How many of the filters behind the Filters button are set.
export const filterCount = (filters) => [filters.minAlt, filters.maxAlt, filters.minNm]
  .filter((value) => number(value) !== undefined).length + (filters.emergency ? 1 : 0);

export const isFiltered = (filters) => Boolean(filters.q.trim()) || filterCount(filters) > 0
  || Object.keys(rangeBounds(filters)).length > 0;

// The relative URL of one page of the search.
export function flightsUrl(filters, cursor = '', now = new Date(), zone = undefined) {
  const params = new URLSearchParams();
  if (filters.q.trim()) params.set('q', filters.q.trim());
  const { from, to } = rangeBounds(filters, now, zone);
  if (from) params.set('from', from);
  if (to) params.set('to', to);
  for (const [name, value] of [
    ['min_alt', filters.minAlt], ['max_alt', filters.maxAlt], ['min_nm', filters.minNm],
  ]) {
    if (number(value) !== undefined) params.set(name, String(number(value)));
  }
  if (filters.emergency) params.set('emergency', '1');
  if (cursor) params.set('cursor', cursor);
  params.set('limit', String(PAGE_SIZE));
  return `api/flights?${params}`;
}

// A flight that grew between two pages must not show twice.
export function appendPage(flights, more) {
  const seen = new Set(flights.map((flight) => flight.id));
  return [...flights, ...more.filter((flight) => !seen.has(flight.id))];
}

export function formatDuration(flight) {
  const seconds = Math.round((Date.parse(flight.last) - Date.parse(flight.first)) / 1000);
  if (!(seconds >= 0)) return UNKNOWN;
  if (seconds < 60) return `${seconds} s`;
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return `${minutes} min`;
  return `${Math.floor(minutes / 60)} h ${minutes % 60} min`;
}

// Kept together: "9:09 PM" must not wrap before "PM".
export const formatClock = (time, locale, zone = undefined) => new Date(time)
  .toLocaleTimeString(locale, { hour: 'numeric', minute: '2-digit', timeZone: zone })
  .replace(/\s/g, '\u00a0');

// The year shows only for flights of another one.
export function formatWhen(time, locale, now = new Date(), zone = undefined) {
  const date = new Date(time);
  const day = date.toLocaleDateString(locale, {
    month: 'short',
    day: 'numeric',
    year: dayIn(date, zone).slice(0, 4) === dayIn(now, zone).slice(0, 4) ? undefined : 'numeric',
    timeZone: zone,
  });
  return `${day}, ${formatClock(time, locale, zone)}`;
}

function formatSpan(low, high, render) {
  if (low === undefined && high === undefined) return UNKNOWN;
  if (low === undefined || high === undefined || low === high) return render(high ?? low);
  return `${render(low, true)}–${render(high)}`;
}

export const formatAltitudes = (flight) => formatSpan(flight.min_alt, flight.max_alt,
  (value, bare) => (bare ? String(value) : `${value} ft`));

export const formatDistances = (flight) => formatSpan(flight.min_nm, flight.max_nm,
  (value, bare) => (bare ? value.toFixed(1) : formatDistance(value)));

export const emergencyText = (flight) => (
  flight.emergency ? emergencyMeaning(flight) || flight.emergency : ''
);

// What the maps draw for a chosen flight.
export function flightDrawing(id, track, color, locale, zone = undefined) {
  const points = track || [];
  const ends = points.length ? [
    { kind: 'start', text: `Start ${formatClock(points[0].t * 1000, locale, zone)}`, point: points[0] },
    {
      kind: 'end',
      text: `End ${formatClock(points[points.length - 1].t * 1000, locale, zone)}`,
      point: points[points.length - 1],
    },
  ] : [];
  return {
    id, points, color, ends,
  };
}
