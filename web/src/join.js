// One trail from two sources: own reception and the online service. No DOM access.
import { hasPosition, visibleTrails } from './lib.js';
import { attachedTrail, thinPath, TRAIL_AGE_S } from './online.js';
import { smoothPath } from './smooth.js';

// An own silence longer than this is filled with online points.
export const OWN_GAP_S = 60;
// Online points this close in time to an own one are left out: the clocks differ.
export const CLOCK_SLACK_S = 5;
// No point is kept longer than this.
const MAX_TRAIL_S = 600;

const marked = new WeakMap();

// The same object each time, so that what is cached by point stays cached.
function mark(point) {
  if (!marked.has(point)) marked.set(point, { ...point, online: true });
  return marked.get(point);
}

// Whether there is room for an online point at t: before the own trail, after it, or inside
// a long silence of it, and clear of every own point.
function fits(own, t) {
  const next = own.findIndex((point) => point.t >= t);
  if (own.some((point) => Math.abs(point.t - t) <= CLOCK_SLACK_S)) return false;
  return next <= 0 || own[next].t - own[next - 1].t > OWN_GAP_S;
}

// The points of both in time order, online ones marked. now is the server's time, for their
// age. marker is the online aircraft the trail ends at; without one it is drawn from own
// reception and ends at the last own point. An own trail that gains nothing is returned as
// it is.
export function joinTrail(own, online, now, marker) {
  const end = marker ? marker.t : own.at(-1)?.t;
  const kept = online.filter((point) => !(point.t > end) && fits(own, point.t)
    && (now - point.t <= TRAIL_AGE_S
      // Older ones stay while an own point is older still, so that no hole opens.
      || (own[0]?.t < point.t && now - point.t <= MAX_TRAIL_S))).map(mark);
  const before = marker ? own.filter((point) => !(point.t > end)) : own;
  if (!kept.length && !marker) return own;
  const trail = [...before, ...kept].sort((a, b) => a.t - b.t);
  if (!marker || !hasPosition(marker)) return trail;
  if (before.some((point) => Math.abs(point.t - end) <= CLOCK_SLACK_S)) return trail;
  const ended = attachedTrail(trail, marker);
  if (ended.length > trail.length) ended[ended.length - 1].online = true;
  return ended;
}

const same = (a, b) => a.length === b.length && a.every((point, i) => point.t === b[i].t
  && point.lat === b[i].lat && point.lon === b[i].lon && point.online === b[i].online);

// The trails to draw while online aircraft are shown. own: Map of hex to own points;
// aircraft: the own ones; drawn: the online ones marked on the maps; store: Map of hex to
// online points. memory keeps, from call to call, what has not changed, so that nothing is
// worked out or drawn again for it.
// Returns {trails: own trails by hex, online: drawn with their trail}.
export function joinSources({
  own, aircraft, drawn, store, now,
}, memory) {
  const seen = new Set();
  const keep = (key, trail) => {
    seen.add(key);
    const known = memory.get(key);
    if (known && same(known.trail, trail)) return known;
    const entry = { trail };
    memory.set(key, entry);
    return entry;
  };
  const trails = new Map(own);
  for (const item of aircraft) {
    const points = own.get(item.hex);
    const extra = store.get(item.hex);
    if (!hasPosition(item) || !points?.length || !extra?.length) continue;
    const joined = joinTrail(points, extra, now ?? points.at(-1).t);
    if (joined !== points) trails.set(item.hex, keep(`own ${item.hex}`, joined).trail);
  }
  const online = drawn.map((item) => {
    const entry = keep(`online ${item.hex}`, joinTrail(own.get(item.hex) ?? [],
      store.get(item.hex) ?? [], now ?? item.t, item));
    if (entry.item !== item) {
      entry.item = item;
      entry.drawn = { ...item, trail: entry.trail };
    }
    return entry.drawn;
  });
  for (const key of memory.keys()) if (!seen.has(key)) memory.delete(key);
  return { trails, online };
}

const split = new WeakMap();

// The drawn path of a trail, smoothed as a whole and then cut where the source changes:
// [{online, points}], each run starting where the one before ends. A piece has the own look
// only when both received points at its ends are own. Online runs are thinned.
export function trailRuns(trail) {
  if (split.has(trail)) return split.get(trail);
  const path = smoothPath(trail);
  const runs = [];
  let from = 0;
  for (let i = 1; i < path.length; i += 1) {
    if (path[i].estimated) continue;
    const online = Boolean(path[from].online || path[i].online);
    const piece = path.slice(from, i + 1);
    const last = runs.at(-1);
    if (last?.online === online) last.points.push(...piece.slice(1));
    else runs.push({ online, points: piece });
    from = i;
  }
  for (const run of runs) if (run.online) run.points = thinPath(run.points);
  split.set(trail, runs);
  return runs;
}

export const ownRuns = (trail) => trailRuns(trail).filter((run) => !run.online);
export const onlineRuns = (trail) => trailRuns(trail).filter((run) => run.online);
export const hasOnline = (trail) => trail.some((point) => point.online);
export const hasOwn = (trail) => trail.some((point) => !point.online);

// What has a trail in the own look: the own aircraft on the maps, and the online ones that
// have an own part behind them. A Map of hex to {points, item}; item gives the color.
export function ownLook(trails, aircraft, online) {
  const items = new Map(aircraft.map((item) => [item.hex, item]));
  const looks = new Map(Array.from(visibleTrails(trails, aircraft),
    ([hex, points]) => [hex, { points, item: items.get(hex) }]));
  for (const { hex, emergency, trail } of online) {
    if (trail && hasOwn(trail)) looks.set(hex, { points: trail, item: { hex, emergency } });
  }
  return looks;
}

// What has a trail, or a part of one, in the online look: [{hex, emergency, trail}].
export function onlineLook(trails, aircraft, online) {
  const emergencies = new Map(aircraft.map((item) => [item.hex, item.emergency]));
  return [
    ...Array.from(visibleTrails(trails, aircraft),
      ([hex, trail]) => ({ hex, emergency: emergencies.get(hex), trail })),
    ...online.map(({ hex, emergency, trail }) => ({ hex, emergency, trail })),
  ].filter(({ trail }) => trail?.length > 1 && hasOnline(trail));
}
