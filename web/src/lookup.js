// Rules for the adsbdb lookup of one aircraft.
const HEX = /^[0-9a-f]{6}$/i;
const CALLSIGN = /^[A-Z0-9]{2,8}$/;

// Undefined for addresses that cannot be looked up, such as non-ICAO ones.
export function lookupUrl(hex, callsign) {
  if (!HEX.test(hex)) return undefined;
  const query = CALLSIGN.test(callsign || '') ? `?callsign=${callsign}` : '';
  return `api/lookup/${hex}${query}`;
}

export const airportCode = (airport) => airport?.iata || airport?.icao || '–';
export const airportPlace = (airport) => airport?.city || airport?.name || '–';

export function typeName(aircraft, fallback) {
  const name = [aircraft.manufacturer, aircraft.type].filter(Boolean).join(' ');
  if (!name) return aircraft.icao_type || fallback || '–';
  return aircraft.icao_type ? `${name} (${aircraft.icao_type})` : name;
}
