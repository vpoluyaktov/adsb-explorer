// The status block at the top left of the scope, as on STARS. No DOM access.
import { filterActive } from './features.js';

const two = (value) => String(value).padStart(2, '0');

// UTC as HHMM/SS.
export function utcTime(now) {
  const at = new Date(now);
  return `${two(at.getUTCHours())}${two(at.getUTCMinutes())}/${two(at.getUTCSeconds())}`;
}

// "XXX 29.92", without the leading K of US codes; empty when unavailable.
export function pressureText(weather) {
  if (!weather?.available || !weather.station || !Number.isFinite(weather.altimeter)) return '';
  const station = /^K[A-Z0-9]{3}$/.test(weather.station) ? weather.station.slice(1) : weather.station;
  return `${station} ${weather.altimeter.toFixed(2)}`;
}

// The lines shown now. A past flight has only the range; a replay says so in place of the
// time and pressure of now.
export function statusLines({
  now, weather, range, filter, past, replay,
}) {
  const bound = (value, open) => String(value ?? open).padStart(3, '0');
  return [
    ['time', replay ? 'REPLAY' : !past && utcTime(now)],
    ['pressure', !past && !replay && pressureText(weather)],
    ['range', `${Math.round(range)}NM`],
    ['filter', !past && filterActive(filter) && `${bound(filter.low, 0)} ${bound(filter.high, 999)}`],
  ].filter(([, text]) => text).map(([key, text]) => ({ key, text }));
}
