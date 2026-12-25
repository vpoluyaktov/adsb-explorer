// The drawn path of a trail or a stored track: no DOM, and no change to the points given.

// A longer silence than this is drawn as a curve.
export const SMOOTH_GAP_S = 5;
const MAX_ADDED = 30;
// Received points this close in time to a gap tell the direction flown there.
const DIRECTION_WINDOW_S = 20;
// Shorter gaps are smaller than position jitter.
const MIN_CHORD_NM = 0.1;
// A direction further off the straight line than this has no plausible curve,
const MAX_OFF_CHORD = (100 * Math.PI) / 180;
// unless both ends turn the same way: then it is one turn, judged as a whole.
const MAX_OFF_CHORD_TURN = (135 * Math.PI) / 180;
const MAX_TOTAL_TURN = (200 * Math.PI) / 180;
// An end this close to the straight line turns neither way.
const NO_TURN = (10 * Math.PI) / 180;
// Both ends further off than this to the same side make an S no aircraft is likely to fly.
const MAX_S_BEND = (60 * Math.PI) / 180;
// Longer tangents than the gap make wide turns round; more than this overshoots.
const MAX_TANGENT = 1.6;
// How finely a curve is measured before its points are placed where it bends.
const MEASURE_STEPS = 120;
// Share of the added points placed by the bending rather than evenly.
const BEND_SHARE = 0.85;
const SEGMENT_TURN = (6 * Math.PI) / 180;
const NM_PER_DEGREE = 60;
// A reported heading further than this from the direction the points show is not used.
const MAX_HEADING_OFF = (45 * Math.PI) / 180;

// Unit vector, or undefined for no direction.
function unit(x, y) {
  const length = Math.hypot(x, y);
  return length > 1e-9 ? [x / length, y / length] : undefined;
}

// Signed angle from the direction a to the direction b.
const angle = (a, b) => Math.atan2(a[0] * b[1] - a[1] * b[0], a[0] * b[0] + a[1] * b[1]);

// The direction at b of the circle through a, b and c: between the two chords, and nearer to
// the shorter one, so that a long way on one side does not decide it.
function tangent(a, b, c) {
  const [before, after] = [[b[0] - a[0], b[1] - a[1]], [c[0] - b[0], c[1] - b[1]]];
  const [u, v] = [unit(...before), unit(...after)];
  if (!u || !v) return u ?? v;
  const [m, n] = [Math.hypot(...after), Math.hypot(...before)];
  return unit(u[0] * m + v[0] * n, u[1] * m + v[1] * n);
}

// The direction flown at point k, judged from the side given by step (-1 before, 1 after):
// a line fitted over time to the points received without a gap, which jitter hardly bends.
// A point received alone takes the circle through its neighbors, the same for both sides.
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
  if (run.length === 2) {
    const [a, b] = [at[Math.min(...run)], at[Math.max(...run)]];
    return unit(b[0] - a[0], b[1] - a[1]);
  }
  // At the very start and end there is one neighbor only, which gives the straight line.
  return tangent(at[Math.max(0, k - 1)], at[k], at[Math.min(at.length - 1, k + 1)]);
}

// The direction the curve takes at point k: the heading the aircraft reported there, in
// compass degrees, unless the received points contradict it.
function heading(points, at, k, step, gap) {
  const flown = direction(points, at, k, step, gap);
  const { track } = points[k];
  if (!Number.isFinite(track)) return flown;
  const radians = (track * Math.PI) / 180;
  const reported = [Math.sin(radians), Math.cos(radians)];
  return flown && Math.abs(angle(flown, reported)) > MAX_HEADING_OFF ? flown : reported;
}

// Where along the curve to put the added points: close together where it bends.
function spread(position, seconds) {
  const dense = Array.from({ length: MEASURE_STEPS + 1 }, (_, i) => position(i / MEASURE_STEPS));
  const headings = dense.slice(1).map((p, i) => [p[0] - dense[i][0], p[1] - dense[i][1]]);
  const turns = headings.map((h, i) => (i ? Math.abs(angle(headings[i - 1], h)) : 0));
  const total = turns.reduce((sum, turn) => sum + turn, 0);
  const added = Math.min(MAX_ADDED,
    Math.ceil(Math.max(seconds / 3, total / SEGMENT_TURN / BEND_SHARE)));
  const bend = total > 1e-3 ? BEND_SHARE : 0;
  const places = [];
  let done = 0;
  turns.forEach((turn, i) => {
    const part = (bend ? (bend * turn) / total : 0) + (1 - bend) / MEASURE_STEPS;
    while (places.length < added && done + part >= (places.length + 1) / (added + 1)) {
      places.push((i + ((places.length + 1) / (added + 1) - done) / part) / MEASURE_STEPS);
    }
    done += part;
  });
  return places;
}

// Points along a cubic Hermite curve from a to b, or undefined if it would not be plausible.
// A turn back is drawn when both ends turn the same way, as onto a final approach.
function curve(a, b, d0, d1, seconds) {
  const chord = [b[0] - a[0], b[1] - a[1]];
  const length = Math.hypot(...chord);
  if (length < MIN_CHORD_NM) return undefined;
  const straight = unit(...chord);
  const [off0, off1] = [angle(straight, d0 ?? straight), angle(straight, d1 ?? straight)];
  const [size0, size1] = [Math.abs(off0), Math.abs(off1)];
  // Leaving to one side of the straight line and arriving from the other is one turn.
  const oneTurn = off0 * off1 <= 0 || Math.min(size0, size1) < NO_TURN;
  const limit = oneTurn ? MAX_OFF_CHORD_TURN : MAX_OFF_CHORD;
  if (size0 > limit || size1 > limit || Math.abs(off1 - off0) > MAX_TOTAL_TURN
    || (!oneTurn && Math.min(size0, size1) > MAX_S_BEND)) return undefined;
  // As long as it takes to follow a circle's arc, within limits.
  const reach = length * Math.min(MAX_TANGENT, 1 / Math.cos((size0 + size1) / 4) ** 2);
  const m0 = (d0 ?? straight).map((v) => v * reach);
  const m1 = (d1 ?? straight).map((v) => v * reach);
  const position = (u) => {
    const u2 = u * u;
    const u3 = u2 * u;
    return [0, 1].map((k) => (2 * u3 - 3 * u2 + 1) * a[k] + (u3 - 2 * u2 + u) * m0[k]
      + (-2 * u3 + 3 * u2) * b[k] + (u3 - u2) * m1[k]);
  };
  return spread(position, seconds).map((u) => [u, ...position(u)]);
}

// Curves already worked out, by the point they start at. Trails grow and are pruned but keep
// their points, so that a gap is measured once rather than with every new point.
const curves = new WeakMap();

function cachedCurve(from, to, a, b, d0, d1) {
  // The first point of a trail sets the plane, which moves when that point is pruned.
  const key = [...d0 ?? [], ...d1 ?? [], b[0] - a[0], b[1] - a[1]];
  const known = curves.get(from);
  if (known?.to === to && known.key.length === key.length
    && known.key.every((value, i) => Math.abs(value - key[i]) < 1e-3)) return known.added;
  // Relative to the start, so that it holds wherever the plane is.
  const added = curve([0, 0], [b[0] - a[0], b[1] - a[1]], d0, d1, to.t - from.t);
  curves.set(from, { to, key, added });
  return added;
}

// The points, {t, lat, lon, alt?, track?} in time order, with estimated ones added in the gaps.
// Received points are returned as they are; added ones are marked estimated.
export function smoothPath(points, gap = SMOOTH_GAP_S) {
  // Two points alone show no turn, unless the aircraft reported one.
  if (points.length < 2
    || (points.length === 2 && !points.some((p) => Number.isFinite(p.track)))) return [...points];
  const [{ lat: lat0, lon: lon0 }] = points;
  const east = NM_PER_DEGREE * Math.cos((lat0 * Math.PI) / 180);
  const at = points.map((p) => [(p.lon - lon0) * east, (p.lat - lat0) * NM_PER_DEGREE]);
  const path = [points[0]];
  for (let i = 1; i < points.length; i += 1) {
    const [from, to] = [points[i - 1], points[i]];
    const seconds = to.t - from.t;
    if (seconds > gap) {
      // At the very start and end the neighbor is across the gap: straight in or out.
      const added = cachedCurve(from, to, at[i - 1], at[i], heading(points, at, i - 1, -1, gap),
        heading(points, at, i, 1, gap));
      for (const [u, dx, dy] of added ?? []) {
        const [x, y] = [at[i - 1][0] + dx, at[i - 1][1] + dy];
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
