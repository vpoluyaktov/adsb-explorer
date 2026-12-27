// What a replay shows at a given time, from the stored points. No clock, DOM or map.
import { bearingDeg, distanceNm, TRAIL_MAX_AGE_S } from '../lib.js';
import { smoothPath } from '../smooth.js';

// Points at most this far apart are flown between; longer silence is not bridged.
export const BRIDGE_S = 60;
// As long as a live aircraft stays without a new position.
export const HOLD_S = 60;
// Ground speed and climb are taken from this far around the time, on either side.
const WINDOW_S = 8;
const MIN_SPAN_S = 4;
const ALT_STEP_FT = 25;
const RATE_STEP_FPM = 64;

export function parsePoint([t, lat, lon, alt, track]) {
  const point = { t, lat, lon };
  if (alt !== null && alt !== undefined) point.alt = alt;
  if (track !== null && track !== undefined) point.track = track;
  return point;
}

// One answer of /api/replay with its points as objects. They are made once, so that what is
// cached by point stays cached while ranges come and go.
export const parseChunk = (body) => body.flights
  .map((flight) => ({ ...flight, points: flight.points.map(parsePoint) }));

// chunks: parsed answers of adjoining ranges, in time order. Returns a Map of hex to
// {points, owners, path, at}: the received points without repeats, the flight of each, the
// drawn path, and where on it each received point is.
export function buildTimeline(chunks) {
  const found = new Map();
  for (const flights of chunks) {
    for (const flight of flights) {
      let byTime = found.get(flight.hex);
      if (!byTime) {
        byTime = new Map();
        found.set(flight.hex, byTime);
      }
      for (const point of flight.points) {
        if (!byTime.has(point.t)) byTime.set(point.t, { point, flight });
      }
    }
  }
  const timeline = new Map();
  for (const [hex, byTime] of found) {
    const entries = [...byTime.values()].sort((a, b) => a.point.t - b.point.t);
    const points = entries.map((entry) => entry.point);
    const path = smoothPath(points);
    const at = [];
    for (let i = 0; i < path.length; i += 1) if (!path[i].estimated) at.push(i);
    timeline.set(hex, {
      hex, points, owners: entries.map((entry) => entry.flight), path, at,
    });
  }
  return timeline;
}

// The index of the last item with a time of at most t, or -1.
function lastAt(items, t) {
  let low = 0;
  let high = items.length - 1;
  while (low <= high) {
    const middle = (low + high) >> 1;
    if (items[middle].t <= t) low = middle + 1;
    else high = middle - 1;
  }
  return high;
}

const mix = (a, b, share) => a + (b - a) * share;
const mixAngle = (a, b, share) => (mix(a, a + ((((b - a) % 360) + 540) % 360) - 180, share)
  + 360) % 360;

const bridged = (points, i) => points[i] && points[i + 1]
  && points[i + 1].t - points[i].t <= BRIDGE_S;

// Speed in knots along the path, and climb in ft/min, around t. i is the received point
// before t; only points flown between count.
function rates({ points, path, at }, i, t) {
  let low = i;
  while (bridged(points, low - 1) && points[low].t > t - WINDOW_S) low -= 1;
  let high = i;
  while (bridged(points, high) && points[high].t < t + WINDOW_S) high += 1;
  const seconds = points[high].t - points[low].t;
  if (seconds < MIN_SPAN_S) return {};
  let nm = 0;
  for (let k = at[low]; k < at[high]; k += 1) nm += distanceNm(path[k], path[k + 1]);
  const result = { speed: Math.round((nm / seconds) * 3600) };
  const [from, to] = [points[low].alt, points[high].alt];
  if (from !== undefined && to !== undefined) {
    result.vert_rate = Math.round(((to - from) / seconds) * 60 / RATE_STEP_FPM) * RATE_STEP_FPM;
  }
  return result;
}

// Where an aircraft is at t, or undefined if it is not shown then.
function stateAt(entry, t) {
  const { points, path, at } = entry;
  const i = lastAt(points, t);
  if (i < 0) return undefined;
  const from = points[i];
  const moving = t > from.t && bridged(points, i);
  if (!moving && t - from.t > HOLD_S) return undefined;
  let k = lastAt(path, t);
  let position = { lat: from.lat, lon: from.lon };
  let alt = from.alt;
  let { track } = from;
  if (moving) {
    const to = points[i + 1];
    const [a, b] = [path[k], path[k + 1]];
    const share = (t - a.t) / (b.t - a.t);
    position = { lat: mix(a.lat, b.lat, share), lon: mix(a.lon, b.lon, share) };
    const whole = (t - from.t) / (to.t - from.t);
    if (from.alt !== undefined && to.alt !== undefined) alt = mix(from.alt, to.alt, whole);
    track = from.track !== undefined && to.track !== undefined
      ? mixAngle(from.track, to.track, whole) : bearingDeg(a, b);
  } else {
    k = at[i];
    if (track === undefined && i > 0 && bridged(points, i - 1)) {
      track = bearingDeg(path[k - 1], path[k]);
    }
  }
  return {
    ...position, alt, track, i, k, age: moving ? 0 : t - from.t,
  };
}

// The path flown in the last minutes, ending where the aircraft is drawn.
function trailAt({ path }, state, t) {
  let start = lastAt(path, t - TRAIL_MAX_AGE_S) + 1;
  start = Math.min(start, state.k);
  const trail = path.slice(start, state.k + 1);
  if (trail[trail.length - 1].t < t && state.age === 0) {
    const end = { t, lat: state.lat, lon: state.lon };
    if (state.alt !== undefined) end.alt = state.alt;
    if (state.track !== undefined) end.track = state.track;
    trail.push(end);
  }
  return trail;
}

// {aircraft, trails} at t, in the shape of the live feed. Values never received, such as
// the squawk, are absent.
export function frameAt(timeline, t) {
  const aircraft = [];
  const trails = new Map();
  for (const entry of timeline.values()) {
    const state = stateAt(entry, t);
    if (!state) continue;
    const flight = entry.owners[state.i];
    const item = {
      hex: entry.hex,
      lat: state.lat,
      lon: state.lon,
      seen: state.age,
      seen_pos: state.age,
      ...rates(entry, state.i, Math.min(t, entry.points[state.i].t + (state.age ? 0 : BRIDGE_S))),
      calculated: true,
      replay: true,
    };
    for (const name of ['flight', 'registration', 'type', 'emergency']) {
      if (flight[name]) item[name] = flight[name];
    }
    if (state.alt === 0) item.on_ground = true;
    else if (state.alt !== undefined) {
      item.altitude = Math.round(state.alt / ALT_STEP_FT) * ALT_STEP_FT;
    }
    if (state.track !== undefined) item.track = state.track;
    aircraft.push(item);
    trails.set(entry.hex, trailAt(entry, state, t));
  }
  aircraft.sort((a, b) => a.hex.localeCompare(b.hex));
  return { aircraft, trails };
}

// Where to go from a time without any aircraft, if it lasts more than a minute: the next
// time one appears, or Infinity if the points hold none. Undefined where there is nothing
// to skip. from is the start of the range played.
export function quietUntil(timeline, t, from) {
  let since = from;
  let next = Infinity;
  for (const { points } of timeline.values()) {
    const i = lastAt(points, t);
    if (i >= 0) {
      if ((t > points[i].t && bridged(points, i)) || t - points[i].t <= HOLD_S) return undefined;
      since = Math.max(since, points[i].t + HOLD_S);
    }
    if (points[i + 1]) next = Math.min(next, points[i + 1].t);
  }
  return next - since > HOLD_S ? next : undefined;
}
