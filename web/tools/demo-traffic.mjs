// Invented aircraft, people and records for the README pictures: nothing here was received.
// The receiver is at the Ferry Building in San Francisco.
const HOME = { lat: 37.7955, lon: -122.3937 };
const NOW = Math.floor(Date.now() / 1000);
const NM_PER_DEGREE = 60;
const EAST = NM_PER_DEGREE * Math.cos((HOME.lat * Math.PI) / 180);
const iso = (t) => new Date(t * 1000).toISOString().replace(/\.\d+Z$/, 'Z');

// A smooth curve through [lat, lon, altitude] waypoints (Catmull-Rom), as closely set points
// with the distance along it.
function path(waypoints) {
  const points = [];
  for (let i = 0; i < waypoints.length - 1; i += 1) {
    const four = [i - 1, i, i + 1, i + 2]
      .map((k) => waypoints[Math.min(waypoints.length - 1, Math.max(0, k))]);
    for (let step = 0; step < 40; step += 1) {
      const u = step / 40;
      points.push([0, 1, 2].map((axis) => {
        const [a, b, c, d] = four.map((point) => point[axis]);
        return 0.5 * (2 * b + (c - a) * u + (2 * a - 5 * b + 4 * c - d) * u * u
          + (3 * b - a - 3 * c + d) * u * u * u);
      }));
    }
  }
  points.push(waypoints.at(-1));
  let nm = 0;
  return points.map(([lat, lon, alt], i) => {
    if (i) nm += Math.hypot((lat - points[i - 1][0]) * NM_PER_DEGREE, (lon - points[i - 1][1]) * EAST);
    return {
      lat, lon, alt: Math.max(0, alt), nm,
    };
  });
}

function at(line, nm) {
  const i = Math.max(1, line.findIndex((point) => point.nm >= nm));
  const [a, b] = [line[i - 1], line[i]];
  const u = (nm - a.nm) / (b.nm - a.nm || 1);
  const mix = (key) => a[key] + (b[key] - a[key]) * u;
  const track = (Math.atan2((b.lon - a.lon) * EAST, (b.lat - a.lat) * NM_PER_DEGREE) * 180) / Math.PI;
  return {
    lat: mix('lat'), lon: mix('lon'), alt: Math.round(mix('alt') / 25) * 25, track: (track + 360) % 360,
  };
}

// The received points of the last seconds, newest last, ending where the aircraft is.
function trail(line, speed, seconds, now = NOW) {
  const end = line.at(-1).nm;
  const points = [];
  for (let ago = seconds; ago >= 0; ago -= 5) {
    const nm = end - (speed * ago) / 3600;
    if (nm >= 0) {
      const {
        lat, lon, alt, track,
      } = at(line, nm);
      points.push({
        t: now - ago, lat, lon, alt, track: Math.round(track),
      });
    }
  }
  return points;
}

// hex, callsign, ground speed in kt, vertical rate in ft/min, type, waypoints up to now.
const OWN = [
  ['aff214', 'QBA214', 155, -750, 'B738', [[37.43, -122.02, 7000], [37.49, -122.08, 4200], [37.535, -122.16, 2600], [37.556, -122.22, 1850], [37.574, -122.265, 1250]]],
  ['aff087', 'QFG87', 190, -900, 'A320', [[37.30, -122.20, 11000], [37.38, -122.08, 8000], [37.47, -122.07, 5200], [37.52, -122.13, 3400], [37.538, -122.185, 2500]]],
  ['aff301', 'QPC301', 290, 2200, 'E75L', [[37.610, -122.378, 100], [37.66, -122.362, 2300], [37.725, -122.335, 4800], [37.765, -122.27, 7200], [37.80, -122.19, 9800]]],
  ['aff456', 'QSE456', 170, -700, 'B737', [[37.50, -121.87, 8000], [37.555, -121.98, 5200], [37.61, -122.075, 3100], [37.648, -122.132, 2000], [37.668, -122.165, 1350]]],
  ['aff902', 'N0214DM', 105, 0, 'C172', [[37.72, -122.46, 1500], [37.77, -122.52, 1800], [37.825, -122.515, 2000], [37.845, -122.465, 1900], [37.832, -122.425, 1700], [37.808, -122.40, 1600], [37.78, -122.37, 1500]]],
  ['aff903', 'N0388DM', 95, 100, 'R44', [[37.93, -122.24, 3200], [37.91, -122.30, 3400], [37.875, -122.325, 3500], [37.845, -122.30, 3400]]],
  ['aff132', 'QBA1032', 455, 0, 'B789', [[38.75, -122.60, 35000], [38.45, -122.20, 35000], [38.20, -121.85, 35000], [37.95, -121.60, 35000]]],
  ['aff088', 'QTX88', 260, -1500, 'B763', [[38.35, -122.55, 19000], [38.08, -122.50, 14500], [37.91, -122.40, 10500], [37.80, -122.22, 8000], [37.68, -122.12, 5500]]],
  ['aff512', 'QFG512', 320, 1800, 'A21N', [[37.722, -122.222, 100], [37.755, -122.27, 2500], [37.81, -122.33, 5200], [37.885, -122.41, 8500], [37.94, -122.52, 11800]]],
  ['aff904', 'N0451DM', 140, 0, 'SR22', [[37.98, -121.95, 4500], [37.90, -122.05, 4500], [37.80, -122.09, 4500], [37.74, -122.05, 4500]]],
  ['aff077', 'QPC77', 300, 1900, 'B739', [[37.614, -122.362, 100], [37.632, -122.42, 2200], [37.665, -122.49, 5200], [37.67, -122.58, 8200], [37.62, -122.66, 11000]]],
  ['aff019', 'QSE19', 440, 0, 'A359', [[36.95, -121.60, 24000], [37.10, -121.95, 24000], [37.22, -122.30, 24000], [37.33, -122.62, 24000]]],
].map(([hex, flight, speed, rate, type, waypoints]) => ({
  hex, flight, speed, rate, type, line: path(waypoints),
}));

// One whose older part has a silence of the antenna, filled by the online service.
const TWO_COLORS = 'aff088';
export const SELECTED = 'aff214';

const ownAircraft = OWN.map((plane, i) => {
  const now = at(plane.line, plane.line.at(-1).nm);
  return {
    hex: plane.hex, flight: plane.flight, lat: now.lat, lon: now.lon, altitude: now.alt, speed: plane.speed, track: Math.round(now.track), vert_rate: plane.rate, squawk: plane.flight.startsWith('N') ? '1200' : String(2300 + i * 137 % 700).replace(/[89]/g, '3'), seen: 0.4, seen_pos: 0.8, messages: 800 + i * 211, rssi: -8 - (i % 7) * 2.5,
  };
});

const ownTrails = Object.fromEntries(OWN.map((plane) => {
  const all = trail(plane.line, plane.speed, 600);
  const heard = plane.hex === TWO_COLORS
    ? all.filter((point) => NOW - point.t > 170 || NOW - point.t < 80) : all;
  return [plane.hex, heard];
}));

// Online aircraft around: a gentle turn that ends at the given place.
const ONLINE = [
  [-11, 22, 40, 12000, 1], [-24, 8, 135, 7500, -1], [-30, -12, 310, 16000, 1], [-16, -20, 200, 9500, -1],
  [6, 24, 95, 21000, 1], [21, 17, 260, 31000, -1], [30, 3, 285, 18000, 1], [24, -15, 330, 6000, -1],
  [8, -27, 30, 14000, 1], [-8, -33, 120, 27000, -1], [-38, 20, 160, 36000, 1], [40, 24, 225, 38000, -1],
  [43, -8, 300, 23000, 1], [-44, -2, 75, 33000, -1], [13, 8, 345, 3200, 1], [-6, 12, 250, 2400, -1],
  [17, -6, 140, 4100, 1], [3, -14, 115, 2800, -1], [-19, 1, 20, 5600, 1], [34, -28, 310, 29000, -1],
].map(([x, y, track, altitude, turn], i) => {
  const speed = altitude > 18000 ? 420 : 170 + (i % 5) * 30;
  const back = [];
  let [px, py, heading] = [x, y, track];
  for (let ago = 0; ago <= 180; ago += 10) {
    back.push({
      t: NOW - ago, lat: HOME.lat + py / NM_PER_DEGREE, lon: HOME.lon + px / EAST, alt: altitude, track: Math.round((heading + 360) % 360),
    });
    px -= (speed / 360) * Math.sin((heading * Math.PI) / 180);
    py -= (speed / 360) * Math.cos((heading * Math.PI) / 180);
    heading -= turn * (1.5 + (i % 4));
  }
  const [newest] = back;
  return {
    trail: back.reverse(),
    item: {
      hex: `aff5${String(i).padStart(2, '0')}`, flight: ['QBA', 'QFG', 'QPC', 'QSE', 'QTX'][i % 5] + (310 + i * 47), registration: `N0${610 + i}DM`, type: ['B738', 'A320', 'E75L', 'B39M', 'A21N'][i % 5], lat: newest.lat, lon: newest.lon, altitude, speed, track, vert_rate: 0, squawk: '3214', seen: 1, seen_pos: 2,
    },
  };
});

const gap = ownTrails[TWO_COLORS];
const filled = trail(OWN.find((plane) => plane.hex === TWO_COLORS).line, 260, 600)
  .filter((point) => !gap.some((own) => own.t === point.t));
const onlineTrails = Object.fromEntries([
  ...ONLINE.map(({ item, trail: points }) => [item.hex, points]), [TWO_COLORS, filled],
]);
const twoColors = ownAircraft.find((item) => item.hex === TWO_COLORS);
const onlineAircraft = [...ONLINE.map(({ item }) => item), { ...twoColors, seen: 1, seen_pos: 2 }];

const AIRPORTS = {
  SFO: {
    iata: 'SFO', icao: 'KSFO', name: 'San Francisco Intl', city: 'San Francisco',
  },
  OAK: {
    iata: 'OAK', icao: 'KOAK', name: 'Oakland Intl', city: 'Oakland',
  },
  DEN: {
    iata: 'DEN', icao: 'KDEN', name: 'Denver Intl', city: 'Denver',
  },
  LAX: {
    iata: 'LAX', icao: 'KLAX', name: 'Los Angeles Intl', city: 'Los Angeles',
  },
};
// What a lookup says of each: maker, model, owner, and where an airline flight comes from.
const MODELS = {
  B738: ['Boeing', '737-800'], B739: ['Boeing', '737-900'], B763: ['Boeing', '767-300'], B789: ['Boeing', '787-9'], B737: ['Boeing', '737-700'], A320: ['Airbus', 'A320'], A21N: ['Airbus', 'A321neo'], A359: ['Airbus', 'A350-900'], E75L: ['Embraer', 'E175'], C172: ['Cessna', '172'], R44: ['Robinson', 'R44'], SR22: ['Cirrus', 'SR22'],
};
const OWNERS = { QBA: 'Example Air (demo)', QFG: 'Fog City Airways (demo)', QPC: 'Demo Pacific', QSE: 'Sample Express (demo)' };
const ROUTES = {
  aff214: ['DEN', 'SFO'], aff087: ['LAX', 'SFO'], aff301: ['SFO', 'DEN'], aff456: ['LAX', 'OAK'], aff132: ['DEN', 'LAX'], aff088: ['DEN', 'SFO'], aff512: ['OAK', 'DEN'], aff077: ['SFO', 'LAX'], aff019: ['LAX', 'SFO'],
};

function lookup(hex) {
  const index = OWN.findIndex((plane) => plane.hex === hex);
  const online = ONLINE.find(({ item }) => item.hex === hex)?.item;
  const plane = OWN[index] ?? online;
  if (!plane) return { aircraft: { status: 'unknown' }, route: { status: 'unknown' } };
  const [manufacturer, type] = MODELS[plane.type] ?? MODELS.B738;
  const owner = OWNERS[plane.flight.slice(0, 3)] ?? 'Demo Flying Club';
  const [from, to] = ROUTES[hex] ?? [];
  return {
    aircraft: {
      status: 'ok', registration: online?.registration ?? (plane.flight.startsWith('N') ? plane.flight : `N0${200 + index * 37}QB`), type, icao_type: plane.type, manufacturer, owner, country: 'United States',
    },
    route: from ? {
      status: 'ok', airline: owner, origin: AIRPORTS[from], destination: AIRPORTS[to],
    } : { status: 'unknown' },
  };
}

// Past flights. The first is the one pictured: from the north, a holding loop, then down to SFO.
const PAST = path([[38.22, -122.70, 17000], [38.05, -122.52, 14000],
  [37.93, -122.62, 12000], [38.02, -122.75, 11000], [38.13, -122.62, 10500], [38.00, -122.50, 9500],
  [37.80, -122.34, 7000], [37.62, -122.18, 4500], [37.53, -122.13, 3000], [37.555, -122.22, 1800], [37.6135, -122.357, 100]]);
// All of it was received, so the list and the drawn track agree.
const PAST_SECONDS = Math.ceil((PAST.at(-1).nm * 3600) / 330 / 5) * 5;
const flights = ['QBA884', 'QFG230', 'N0214DM', 'QPC118', 'QSE702', 'QTX41', 'QBA57', 'N0388DM', 'QFG95', 'QPC640']
  .map((flight, i) => {
    const first = NOW - 5400 - i * 2900;
    return {
      id: 500 - i, hex: `aff7${String(i).padStart(2, '0')}`, flight, registration: `N0${720 + i}DM`, type: ['B739', 'A320', 'C172', 'E75L', 'B738'][i % 5], first: iso(first), last: iso(first + (i ? 500 + i * 37 : PAST_SECONDS)), min_alt: i ? 1200 + i * 300 : 100, max_alt: i ? 9000 + i * 2100 : 17000, min_nm: i ? 1.5 + i : 7.4, max_nm: i ? 22 + i * 3 : 29.5, emergency: '', points: i ? 90 + i * 7 : PAST_SECONDS / 5,
    };
  });
Object.assign(flights[9], { max_nm: 142.6, max_alt: 36000 });
const track = trail(PAST, 330, PAST_SECONDS, NOW - 5400 + PAST_SECONDS);
const ZONE = 'America/Los_Angeles';

// Replay: the same invented routes flown over and over for the last three days, but for two
// quiet hours each night.
const DAY = 86400;
const STORED_FROM = NOW - 3 * DAY;
const EMERGENCY_HEX = 'aff903';
const QUIET_UTC = [9 * 3600, 11 * 3600];
const REPLAYED = [
  ...OWN,
  ...[['aff601', 'QBA601', 0, 0.05, -0.09], ['aff602', 'QTX602', 7, -0.06, 0.07]]
    .map(([hex, flight, i, dLat, dLon]) => ({
      ...OWN[i], hex, flight, line: OWN[i].line.map((p) => ({ ...p, lat: p.lat + dLat, lon: p.lon + dLon })),
    })),
].map((plane, i) => {
  const seconds = Math.floor((plane.line.at(-1).nm * 3600) / plane.speed / 5) * 5;
  return {
    ...plane, seconds, period: seconds + 20, offset: (i * 137) % (seconds + 20),
  };
});

const quietAt = (t) => t % DAY >= QUIET_UTC[0] && t % DAY < QUIET_UTC[1];

// The flights with a time inside the range, as [plane, number, first].
function takeoffs(from, to) {
  const [low, high] = [Math.max(from, STORED_FROM), Math.min(to, NOW)];
  return REPLAYED.flatMap((plane) => {
    const found = [];
    for (let n = Math.floor((low - plane.offset - plane.seconds) / plane.period);
      n * plane.period + plane.offset < high; n += 1) {
      const first = n * plane.period + plane.offset;
      if (first + plane.seconds >= low && !quietAt(first) && !quietAt(first + plane.seconds)) {
        found.push([plane, n, first]);
      }
    }
    return found;
  });
}

function replayFlights(from, to) {
  return takeoffs(from, to).map(([plane, n, first]) => {
    const points = [];
    const start = Math.max(0, Math.floor((from - first) / 5) - 1);
    const end = Math.min(plane.seconds / 5, Math.ceil((Math.min(to, NOW) - first) / 5) + 1);
    for (let i = start; i <= end; i += 1) {
      // There and back by turns, so that no route starts where its last did not end.
      const back = Math.abs(n % 2) === 1;
      const flown = (plane.speed * i * 5) / 3600;
      const {
        lat, lon, alt, track,
      } = at(plane.line, back ? plane.line.at(-1).nm - flown : flown);
      points.push([first + i * 5, +lat.toFixed(5), +lon.toFixed(5), alt,
        Math.round(back ? track + 180 : track) % 360]);
    }
    return {
      id: (n % 1000000) * 100 + REPLAYED.indexOf(plane),
      hex: plane.hex,
      flight: plane.flight,
      registration: '',
      type: plane.type,
      emergency: plane.hex === EMERGENCY_HEX && Math.floor(first / 3600) % 3 === 0 ? 'general' : '',
      source: 'receiver',
      first: iso(first),
      last: iso(first + plane.seconds),
      points,
    };
  }).filter((flight) => flight.points.length).sort((a, b) => a.points[0][0] - b.points[0][0]);
}

function replayActivity(from, to) {
  const flying = takeoffs(from, to);
  const counts = Array.from({ length: Math.ceil((to - from) / 300) }, (_, i) => flying
    .filter(([plane, , first]) => first < from + (i + 1) * 300 && first + plane.seconds >= from + i * 300)
    .length);
  return {
    from: iso(from), to: iso(to), step: 300, counts, first: iso(STORED_FROM), last: iso(NOW - 5), time_zone: ZONE,
  };
}

// The answer to a GET of the app's API, or undefined. query is what follows the route.
export function answer(route, query = new URLSearchParams()) {
  const [from, to] = ['from', 'to'].map((name) => Math.floor(Date.parse(query.get(name)) / 1000));
  if (route === '/api/replay') {
    return {
      from: iso(from), to: iso(to), time_zone: ZONE, flights: replayFlights(from, to),
    };
  }
  if (route === '/api/replay/activity') return replayActivity(from, to);
  if (route === '/api/replay/days') {
    const days = [3, 2, 1, 0].map((ago) => new Date((NOW - ago * DAY) * 1000)
      .toLocaleDateString('en-CA', { timeZone: ZONE }));
    return {
      days, first: iso(STORED_FROM), last: iso(NOW - 5), time_zone: ZONE,
    };
  }
  if (route === '/api/me') {
    return {
      username: 'demo', role: 'admin', must_change_password: false, online: true, online_source: 'adsb.lol',
    };
  }
  if (route === '/api/trails') return { trails: ownTrails };
  if (route === '/api/online') {
    return {
      state: 'ok', time: new Date().toISOString(), refresh: 10, source: 'adsb.lol', aircraft: onlineAircraft,
    };
  }
  if (route === '/api/online/trails') return { trails: onlineTrails };
  if (route.startsWith('/api/lookup/')) return lookup(route.split('/')[3]);
  if (route === '/api/weather') {
    return {
      available: true, station: 'KSFO', altimeter: 30.02, observed_at: NOW - 600, source: 'Aviation Weather Center',
    };
  }
  if (route === '/api/history') {
    const best = flights[9];
    return {
      time_zone: ZONE,
      farthest: {
        hex: best.hex, flight: best.flight, nm: 142.6, time: best.first, altitude: 36000, flight_id: best.id,
      },
      today: { day: iso(NOW).slice(0, 10), aircraft: 214, farthest_nm: 96.4 },
      recording: true,
      days: [3, 2, 1, 0].map((ago) => ({
        day: new Date((NOW - ago * DAY) * 1000).toLocaleDateString('en-CA', { timeZone: ZONE }),
        aircraft: 214 - ago * 17,
        farthest_nm: 96.4,
      })),
    };
  }
  if (route === '/api/flights') {
    return {
      time_zone: ZONE, flights, next: '', recording: true,
    };
  }
  const flight = flights.find((item) => route === `/api/flights/${item.id}`);
  return flight && { ...flight, track };
}

// Messages of the selected aircraft as the app's decoder reads them, so that an opened one is
// explained field by field.
const DECODED = [
  {
    hex: '8DAFF21499148B08F8349C35FAC0',
    df: 17,
    icao: 'aff214',
    kind: 'velocity',
    text: 'Ground speed 155 kt, track 297°, descending 768 ft/min',
    fields: [
      { name: 'Format', bits: [1, 5], value: '17', text: 'ADS-B from a transponder' },
      { name: 'Capability', bits: [6, 8], value: '5', text: 'Modern transponder, airborne' },
      { name: 'Address', bits: [9, 32], value: 'AFF214', text: 'Unique number of the aircraft' },
      { name: 'Type code', bits: [33, 37], value: '19', text: 'A speed and direction report' },
      { name: 'Subtype', bits: [38, 40], value: '1', text: 'Speed over the ground' },
      { name: 'Intent change', bits: [41, 41], value: '0', text: 'No change of the crew\'s settings reported' },
      { name: 'IFR capability', bits: [42, 42], value: '0', text: 'Not marked as equipped for instrument flight' },
      { name: 'Speed accuracy', bits: [43, 45], value: '2', text: 'Speed error under 3 m/s' },
      { name: 'East-west direction', bits: [46, 46], value: '1', text: 'Toward the west' },
      { name: 'East-west speed', bits: [47, 56], value: '139', text: '138 kt toward the west' },
      { name: 'North-south direction', bits: [57, 57], value: '0', text: 'Toward the north' },
      { name: 'North-south speed', bits: [58, 67], value: '71', text: '70 kt toward the north' },
      { name: 'Climb source', bits: [68, 68], value: '1', text: 'Measured by air pressure' },
      { name: 'Climb direction', bits: [69, 69], value: '1', text: 'Descending' },
      { name: 'Climb rate', bits: [70, 78], value: '13', text: 'Descending 768 ft/min' },
      { name: 'Spare', bits: [79, 80], value: '0', text: 'Not used' },
      { name: 'Height difference direction', bits: [81, 81], value: '1', text: 'GPS height is below the pressure altitude' },
      { name: 'Height difference', bits: [82, 88], value: '28', text: 'GPS height is 675 ft below the pressure altitude' },
      { name: 'Checksum', bits: [89, 112], value: '35FAC0', text: 'Used to detect transmission errors' },
    ],
  },
  {
    hex: '5DAFF214C3D788',
    df: 11,
    icao: 'aff214',
    kind: 'all_call',
    text: 'Here I am, AFF214',
    fields: [
      { name: 'Format', bits: [1, 5], value: '11', text: 'Answer to a radar asking who is there' },
      { name: 'Capability', bits: [6, 8], value: '5', text: 'Modern transponder, airborne' },
      { name: 'Address', bits: [9, 32], value: 'AFF214', text: 'Unique number of the aircraft' },
      { name: 'Checksum', bits: [33, 56], value: 'C3D788', text: 'Detects errors; may include the radar\'s number' },
    ],
  },
  {
    hex: '0000013AA0B28B',
    df: 0,
    icao: 'aff214',
    kind: 'air_to_air',
    text: 'Air-to-air reply, 1250 ft, airborne',
    fields: [
      { name: 'Format', bits: [1, 5], value: '0', text: 'Reply used between aircraft to avoid collisions' },
      { name: 'Vertical status', bits: [6, 6], value: '0', text: 'The aircraft is airborne' },
      { name: 'Cross-link', bits: [7, 7], value: '0', text: 'Cannot pass data on to other aircraft this way' },
      { name: 'Spare', bits: [8, 8], value: '0', text: 'Not used' },
      { name: 'Sensitivity', bits: [9, 11], value: '0', text: 'No collision avoidance setting reported' },
      { name: 'Spare', bits: [12, 13], value: '0', text: 'Not used' },
      { name: 'Reply information', bits: [14, 17], value: '0', text: 'No working collision avoidance system' },
      { name: 'Spare', bits: [18, 19], value: '0', text: 'Not used' },
      { name: 'Altitude', bits: [20, 32], value: '314', text: '1250 ft' },
      { name: 'Address and checksum', bits: [33, 56], value: 'A0B28B', text: 'Checksum mixed with the address AFF214' },
    ],
  },
];

// Runs in the page, before the app: the two live streams and the device's saved choices.
function fakes(prefs, aircraft, location, decoded) {
  localStorage.clear();
  for (const [key, value] of Object.entries(prefs)) localStorage.setItem(`adsb.${key}`, value);
  const hex = (n, length) => Array.from({ length }, (_, i) => ((n * 2654435761 + i * 40503) % 16).toString(16)).join('').toUpperCase();
  const climb = (rate) => (rate > 100 && 'climbing') || (rate < -100 && 'descending') || 'level';
  const KINDS = [
    ['position', 17, (plane) => `Position: ${plane.altitude.toLocaleString('en-US')} ft`],
    ['velocity', 17, (plane) => `Flying ${plane.speed} kt, heading ${plane.track}°, ${climb(plane.vert_rate)}`],
    ['identification', 17, (plane) => `Callsign ${plane.flight}`],
    ['altitude', 4, (plane) => `Altitude ${plane.altitude.toLocaleString('en-US')} ft`],
    ['squawk', 5, (plane) => `Squawk ${plane.squawk}`],
    ['all_call', 11, () => 'Here I am: transponder answering'],
    ['air_to_air', 0, () => 'Answer to another airplane’s collision check'],
  ];
  let n = 0;
  const message = (t) => {
    n += 1;
    const [kind, df, text] = KINDS[[0, 1, 0, 1, 5, 3, 0, 1, 2, 6, 4, 0, 1, 3][n % 14]];
    const plane = aircraft[(n * 7) % aircraft.length];
    const icao = plane.hex;
    const data = df === 17 || df === 11 ? `${(df * 8 + 5).toString(16)}${icao}${hex(n, df === 17 ? 20 : 6)}` : `${(df * 8).toString(16).padStart(2, '0')}${hex(n, 12)}`;
    const sample = decoded.find((item) => item.kind === kind && item.icao === icao.toLowerCase());
    return {
      n, t, hex: data.toUpperCase(), df, icao, rssi: -4 - ((n * 5) % 24), kind, text: text(plane), fields: [], ...sample,
    };
  };
  window.WebSocket = class {
    constructor(url) {
      this.readyState = 1;
      const raw = String(url).endsWith('/ws/raw');
      const send = (data) => this.onmessage?.({ data: JSON.stringify(data) });
      const snapshot = () => send({
        now: new Date().toISOString(), location, decoder: { ok: true, error: '', state: 'running' }, aircraft,
      });
      const batch = (count, spread) => send({
        state: 'ok',
        per_second: 186 + Math.round(Math.sin(n / 40) * 14),
        dropped: 0,
        counts: {
          position: 3120, velocity: 3050, identification: 240, altitude: 1610, squawk: 380, all_call: 1190, air_to_air: 2040, status: 260, other: 12,
        },
        messages: Array.from({ length: count }, (_, i) => message(Date.now() / 1000 - ((count - i) * spread) / count)),
      });
      setTimeout(() => {
        this.onopen?.({});
        if (raw) batch(200, 4);
        else snapshot();
        this.timer = setInterval(() => (raw ? batch(12, 0.25) : snapshot()), raw ? 250 : 1000);
      }, 50);
    }

    close() {
      clearInterval(this.timer);
    }
  };
}

export const pageScript = (prefs) => `if (location.port) (${fakes})(${JSON.stringify(prefs)}, ${JSON.stringify(ownAircraft)}, ${JSON.stringify(HOME)}, ${JSON.stringify(DECODED)});`;
