// The drawn path of a trail or a stored track: no DOM, and no change to the points given.

// A longer silence than this is drawn as a curve.
export const SMOOTH_GAP_S = 5;
const MAX_ADDED = 30;
// Received points this close in time to a gap tell the direction flown there.
const DIRECTION_WINDOW_S = 20;
// Shorter gaps are smaller than position jitter.
const MIN_CHORD_NM = 0.1;
// A direction further off the straight line than this has no plausible curve.
const MAX_OFF_CHORD = (100 * Math.PI) / 180;
// Directions closer to opposite than this contradict each other: a turn back stays straight.
const MAX_TURN = (150 * Math.PI) / 180;
const SEGMENT_TURN = (6 * Math.PI) / 180;
const NM_PER_DEGREE = 60;

// Unit vector, or undefined for no direction.
function unit(x, y) {
  const length = Math.hypot(x, y);
  return length > 1e-9 ? [x / length, y / length] : undefined;
}

// Signed angle from the direction a to the direction b.
const angle = (a, b) => Math.atan2(a[0] * b[1] - a[1] * b[0], a[0] * b[0] + a[1] * b[1]);

// The direction flown at point k, judged from the side given by step (-1 before, 1 after):
// a line fitted over time to the points received without a gap, which jitter hardly bends,
// or else the direction between the neighbors.
function direction(points, at, k, step, gap) {
  const run = [k];
  for (let i = k + step; i >= 0 && i < points.length; i += step) {
    if (Math.abs(points[i].t - points[i - step].t) > gap
      || Math.abs(points[i].t - points[k].t) > DIRECTION_WINDOW_S) break;
    run.push(i);
  }
  if (run.length > 2) {
    const mean = run.reduce((sum, i) => sum + points[i].t, 0) / run.length;
    let x = 0;
    let y = 0;
    for (const i of run) {
      x += (points[i].t - mean) * at[i][0];
      y += (points[i].t - mean) * at[i][1];
    }
    const fitted = unit(x, y);
    if (fitted) return fitted;
  }
  const [from, to] = [at[Math.max(0, k - 1)], at[Math.min(at.length - 1, k + 1)]];
  // Two points received together are their own neighbors; otherwise look across.
  const [a, b] = run.length === 2 ? [at[Math.min(...run)], at[Math.max(...run)]] : [from, to];
  return unit(b[0] - a[0], b[1] - a[1]);
}

// Points along a cubic Hermite curve from a to b, or undefined if it would not be plausible.
function curve(a, b, d0, d1, seconds) {
  const chord = [b[0] - a[0], b[1] - a[1]];
  const length = Math.hypot(...chord);
  if (length < MIN_CHORD_NM) return undefined;
  const straight = unit(...chord);
  const [off0, off1] = [angle(straight, d0 ?? straight), angle(straight, d1 ?? straight)];
  if (Math.abs(off0) > MAX_OFF_CHORD || Math.abs(off1) > MAX_OFF_CHORD
    || Math.abs(angle(d0 ?? straight, d1 ?? straight)) > MAX_TURN) return undefined;
  const added = Math.min(MAX_ADDED,
    Math.ceil(Math.max(seconds / 3, (Math.abs(off0) + Math.abs(off1)) / SEGMENT_TURN)));
  // Tangents as long as the gap: enough to follow a turn, too short to loop.
  const m0 = (d0 ?? straight).map((v) => v * length);
  const m1 = (d1 ?? straight).map((v) => v * length);
  return Array.from({ length: added }, (_, i) => {
    const u = (i + 1) / (added + 1);
    const u2 = u * u;
    const u3 = u2 * u;
    return [u, ...[0, 1].map((k) => (2 * u3 - 3 * u2 + 1) * a[k] + (u3 - 2 * u2 + u) * m0[k]
      + (-2 * u3 + 3 * u2) * b[k] + (u3 - u2) * m1[k])];
  });
}

// The points, {t, lat, lon, alt?} in time order, with estimated ones added in the gaps.
// Received points are returned as they are; added ones are marked estimated.
export function smoothPath(points, gap = SMOOTH_GAP_S) {
  if (points.length < 3) return [...points];
  const [{ lat: lat0, lon: lon0 }] = points;
  const east = NM_PER_DEGREE * Math.cos((lat0 * Math.PI) / 180);
  const at = points.map((p) => [(p.lon - lon0) * east, (p.lat - lat0) * NM_PER_DEGREE]);
  const path = [points[0]];
  for (let i = 1; i < points.length; i += 1) {
    const [from, to] = [points[i - 1], points[i]];
    const seconds = to.t - from.t;
    if (seconds > gap) {
      // At the very start and end the neighbor is across the gap: straight in or out.
      const added = curve(at[i - 1], at[i], direction(points, at, i - 1, -1, gap),
        direction(points, at, i, 1, gap), seconds);
      for (const [u, x, y] of added ?? []) {
        const point = {
          t: from.t + u * seconds,
          lat: lat0 + y / NM_PER_DEGREE,
          lon: lon0 + x / east,
          estimated: true,
        };
        // Between the two ends, so without overshoot.
        if (from.alt !== undefined && to.alt !== undefined) {
          point.alt = from.alt + u * (to.alt - from.alt);
        }
        path.push(point);
      }
    }
    path.push(to);
  }
  return path;
}
