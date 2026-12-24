// All coordinates are synthetic, around 0,0.
import assert from 'node:assert/strict';
import { test } from 'node:test';

import { extendTrails } from '../src/lib.js';
import { SMOOTH_GAP_S, smoothPath } from '../src/smooth.js';

const NM = 1 / 60; // degrees per nautical mile at the equator
const rad = (degrees) => (degrees * Math.PI) / 180;
const xy = (p) => [p.lon / NM, p.lat / NM];
const at = (t, x, y, alt) => ({
  t, lat: y * NM, lon: x * NM, ...(alt === undefined ? {} : { alt }),
});

// n points a second apart, 0.1 nm each, on a compass-free heading (0 east, 90 north),
// ending (step -1) or starting (step 1) at x, y.
function leg(t, x, y, heading, step, n = 8) {
  const points = Array.from({ length: n }, (_, i) => at(t + step * i,
    x + step * i * 0.1 * Math.cos(rad(heading)), y + step * i * 0.1 * Math.sin(rad(heading))));
  return step < 0 ? points.reverse() : points;
}

// Flying heading h0 up to (0,0), silent, then heading h1 from (x,y).
const across = (h0, x, y, h1, seconds = 60) => [
  ...leg(100, 0, 0, h0, -1), ...leg(100 + seconds, x, y, h1, 1),
];

const estimated = (path) => path.filter((p) => p.estimated);
const headings = (points) => points.slice(1).map((p, i) => {
  const [a, b] = [xy(points[i]), xy(p)];
  return (Math.atan2(b[1] - a[1], b[0] - a[0]) * 180) / Math.PI;
});
const turn = (a, b) => Math.abs(((b - a + 540) % 360) - 180);
const length = (points) => points.slice(1).reduce((sum, p, i) => {
  const [a, b] = [xy(points[i]), xy(p)];
  return sum + Math.hypot(b[0] - a[0], b[1] - a[1]);
}, 0);
function crosses(points) {
  const side = (a, b, c) => Math.sign((b[0] - a[0]) * (c[1] - a[1]) - (b[1] - a[1]) * (c[0] - a[0]));
  const p = points.map(xy);
  for (let i = 1; i < p.length; i += 1) {
    for (let j = i + 2; j < p.length; j += 1) {
      if (side(p[i - 1], p[i], p[j - 1]) * side(p[i - 1], p[i], p[j]) < 0
        && side(p[j - 1], p[j], p[i - 1]) * side(p[j - 1], p[j], p[i]) < 0) return true;
    }
  }
  return false;
}
// The first gap's end points with everything estimated between them.
function bridge(path) {
  const first = path.findIndex((p) => p.estimated);
  const last = path.findLastIndex((p) => p.estimated);
  return path.slice(first - 1, last + 2);
}

test('short trails and trails without a gap stay as received', () => {
  for (const points of [[], [at(0, 0, 0)], [at(0, 0, 0), at(60, 5, 5)], leg(0, 0, 0, 30, 1, 20)]) {
    const path = smoothPath(points);
    assert.deepEqual(path, points);
    assert.notEqual(path, points);
  }
});

test('only silences longer than 5 s are bridged', () => {
  assert.equal(SMOOTH_GAP_S, 5);
  const with_ = (seconds) => estimated(smoothPath(across(0, 3, 3, 90, seconds))).length;
  assert.equal(with_(5), 0);
  assert.ok(with_(6) > 0);
});

test('every received point is kept, unchanged and in order; the input is not touched', () => {
  const points = [...across(0, 3, 3, 90), ...leg(300, 3, 8, 90, 1)];
  const copy = structuredClone(points);
  const path = smoothPath(points);
  assert.deepEqual(path.filter((p) => !p.estimated), points);
  path.filter((p) => !p.estimated).forEach((p, i) => assert.equal(p, points[i]));
  assert.deepEqual(points, copy);
  path.slice(1).forEach((p, i) => assert.ok(p.t >= path[i].t, `time goes back at ${i}`));
});

test('straight flight stays straight across a gap', () => {
  const added = estimated(smoothPath(across(0, 4, 0, 0)));
  assert.ok(added.length > 0);
  for (const p of added) {
    const [x, y] = xy(p);
    assert.ok(Math.abs(y) < 1e-6 && x > 0 && x < 4, `${x},${y}`);
  }
});

test('a turn leaves in the old direction and arrives in the new one', () => {
  const b = bridge(smoothPath(across(0, 5, 5, 90)));
  const h = headings(b);
  assert.ok(turn(h[0], 0) < 8, `leaves at ${h[0]}`);
  assert.ok(turn(h.at(-1), 90) < 8, `arrives at ${h.at(-1)}`);
});

test('a turn back is rounded', () => {
  const b = bridge(smoothPath(across(0, 0, 4, 180)));
  assert.ok(b.length > 10);
  assert.ok(!crosses(b));
  assert.ok(Math.max(...b.map((p) => xy(p)[0])) > 1, 'bulges forward');
});

// No loops, cusps or wild detours for any pair of end directions.
test('every curve is plausible', () => {
  let curved = 0;
  for (let h0 = -180; h0 < 180; h0 += 15) {
    for (let h1 = -180; h1 < 180; h1 += 15) {
      const path = smoothPath(across(h0, 6, 0, h1, 90));
      const added = estimated(path);
      if (!added.length) continue;
      curved += 1;
      const b = bridge(path);
      const name = `headings ${h0}, ${h1}`;
      assert.ok(added.length <= 30, `${name}: ${added.length} points`);
      assert.ok(!crosses(b), `${name}: loop`);
      assert.ok(length(b) <= 6 * 1.7, `${name}: length ${length(b)}`);
      const h = headings(b);
      h.slice(1).forEach((x, i) => assert.ok(turn(h[i], x) <= 20, `${name}: kink of ${turn(h[i], x)}`));
      for (const p of added) {
        const [x, y] = xy(p);
        assert.ok(x > -3 && x < 9 && Math.abs(y) < 5, `${name}: overshoot to ${x},${y}`);
      }
    }
  }
  assert.ok(curved > 100, `${curved} curves`);
});

test('contradictory directions give a straight line', () => {
  const cases = {
    'leaving backwards': across(180, 6, 0, 0),
    'arriving backwards': across(0, 6, 0, 180),
    'S shape': across(90, 6, 0, 90),
    'S shape, other side': across(-90, 6, 0, -90),
    'chord under 0.1 nm': across(0, 0.09, 0, 90),
    'same place': across(0, 0, 0, 180),
  };
  for (const [name, points] of Object.entries(cases)) {
    assert.deepEqual(smoothPath(points), points, name);
  }
});

test('position jitter barely bends the path', () => {
  const points = across(0, 4, 0, 0).map((p, i) => ({ ...p, lat: p.lat + (i % 2 ? 0.01 : -0.01) * NM }));
  for (const p of estimated(smoothPath(points))) assert.ok(Math.abs(xy(p)[1]) < 0.2, `${xy(p)}`);
});

test('a gap next to the first or last point, or between single points', () => {
  for (const points of [
    [at(0, 0, 0), ...leg(60, 3, 0, 0, 1)],
    [...leg(10, 0, 0, 0, -1), at(70, 3, 0)],
    [at(0, 0, 0), at(60, 3, 1), at(120, 6, 1)],
  ]) {
    const path = smoothPath(points);
    assert.deepEqual(path.filter((p) => !p.estimated), points);
    assert.ok(path.every((p) => Number.isFinite(p.lat) && Number.isFinite(p.lon) && Number.isFinite(p.t)));
  }
});

test('altitude is interpolated between the two ends; unknown stays unknown', () => {
  const with_ = (a, b) => {
    const points = across(0, 5, 5, 90);
    points.forEach((p, i) => { const alt = i < 8 ? a : b; if (alt !== undefined) p.alt = alt; });
    return estimated(smoothPath(points));
  };
  const alts = with_(1000, 3000).map((p) => p.alt);
  assert.ok(alts.every((v, i) => v >= (alts[i - 1] ?? 1000) && v <= 3000), String(alts));
  for (const p of [...with_(undefined, 3000), ...with_(1000, undefined)]) assert.equal('alt' in p, false);
});

test('each of several gaps gets at most 30 points', () => {
  const points = [...across(0, 30, 30, 90, 900), ...leg(2000, 0, 60, 180, 1)];
  const path = smoothPath(points);
  let run = 0;
  let runs = 0;
  for (const p of path) {
    if (p.estimated) { if (!run) runs += 1; run += 1; assert.ok(run <= 30); } else run = 0;
  }
  assert.equal(runs, 2);
});

// Directions look at up to 20 s of points after a gap; from then on the path is settled.
test('appending points does not move earlier parts', () => {
  const points = [...across(0, 5, 5, 90), ...leg(400, 5, 12, 90, 1, 60)];
  points.sort((a, b) => a.t - b.t);
  const full = smoothPath(points);
  for (let n = 8 + 25; n <= points.length; n += 1) {
    const path = smoothPath(points.slice(0, n));
    const settled = path.findIndex((p) => p.t > 185);
    const stop = settled < 0 ? path.length : settled;
    assert.deepEqual(path.slice(0, stop), full.slice(0, stop), `after ${n} points`);
  }
});

// Shapes seen in real traffic. Compass headings; the positions are synthetic.
const math = (compass) => 90 - compass;
const toward = ([x, y], nm, compass) => [
  x + nm * Math.cos(rad(math(compass))), y + nm * Math.sin(rad(math(compass))),
];
const corners = (path) => {
  const h = headings(path);
  return h.slice(1).map((x, i) => turn(h[i], x));
};
function assertSmooth(points, name) {
  const copy = structuredClone(points);
  const path = smoothPath(points);
  assert.deepEqual(path.filter((p) => !p.estimated), copy, name);
  assert.ok(Math.max(...corners(path)) <= 20, `${name}: corner of ${Math.max(...corners(path))}`);
  assert.ok(!crosses(path), `${name}: crossing`);
}

test('lone points between gaps in a turn leave no corners', () => {
  // The heading flown up to the first gap: along its chord, or still turning into it.
  for (const before of [333, 345, 355]) {
    const a = [0, 0];
    const lone = toward(a, 10.5, 333);
    const second = toward(lone, 1.8, 206);
    const c = toward(second, 2.7, 195);
    assertSmooth([
      ...leg(100, ...a, math(before), -1),
      at(362, ...lone),
      at(406, ...second),
      ...leg(481, ...c, math(180), 1),
    ], `before ${before}`);
  }
});

test('a wide turn onto final is one smooth curve', () => {
  assertSmooth([
    ...leg(100, 0, 0, math(359), -1),
    ...leg(273, ...toward([0, 0], 7.7, 34), math(147), 1),
  ], 'turn onto final');
});

// Reported headings are compass degrees; across() takes 0 as east and 90 as north.
const reporting = (points, tracks) => points.map((p, i) => (
  tracks[i] === undefined ? p : { ...p, track: tracks[i] }
));
// The headings at the two ends of the gap in across(): its 8th and 9th points.
const ends = (from, to) => ({ 7: from, 8: to });
const startsAlong = (path) => headings(bridge(path))[0];
const endsAlong = (path) => headings(bridge(path)).at(-1);

test('a reported heading that agrees with the points gives the direction', () => {
  const points = across(0, 5, 5, 90);
  const plain = bridge(smoothPath(points));
  const b = smoothPath(reporting(points, ends(60, 30)));
  assert.ok(turn(startsAlong(b), 30) < 8, `leaves at ${startsAlong(b)}`);
  assert.ok(turn(endsAlong(b), 60) < 8, `arrives at ${endsAlong(b)}`);
  assert.ok(turn(headings(plain)[0], 0) < 8);
});

test('a reported heading that contradicts the points is ignored', () => {
  const points = across(0, 5, 5, 90);
  const path = smoothPath(reporting(points, ends(270, 180)));
  assert.deepEqual(estimated(path), estimated(smoothPath(points)));
});

test('the limit for contradicting is 45 degrees', () => {
  const points = across(0, 5, 5, 90);
  const plain = estimated(smoothPath(points));
  assert.notDeepEqual(estimated(smoothPath(reporting(points, ends(46, 0)))), plain);
  assert.deepEqual(estimated(smoothPath(reporting(points, ends(44, undefined)))), plain);
});

test('a heading on one side leaves the other side as calculated', () => {
  const points = across(0, 5, 5, 90);
  const first = smoothPath(reporting(points, ends(60, undefined)));
  assert.ok(turn(startsAlong(first), 30) < 8, `leaves at ${startsAlong(first)}`);
  assert.ok(turn(endsAlong(first), 90) < 8, `arrives at ${endsAlong(first)}`);
  const second = smoothPath(reporting(points, ends(undefined, 30)));
  assert.ok(turn(startsAlong(second), 0) < 8, `leaves at ${startsAlong(second)}`);
  assert.ok(turn(endsAlong(second), 60) < 8, `arrives at ${endsAlong(second)}`);
});

test('a lone point between two gaps is passed on its reported heading', () => {
  const points = [at(0, 0, 0), at(60, 4, 1), at(120, 8, 0)];
  const path = smoothPath(reporting(points, [undefined, 60]));
  const k = path.indexOf(path.find((p) => p.t === 60));
  const h = headings(path);
  assert.ok(turn(h[k - 1], 30) < 8 && turn(h[k], 30) < 8, `${h[k - 1]}, ${h[k]}`);
  const plain = headings(smoothPath(points));
  const j = smoothPath(points).findIndex((p) => p.t === 60);
  assert.ok(turn(plain[j], 0) < 8, `${plain[j]}`);
});

test('headings either side of north are the same direction', () => {
  // Northwards: across() heading 90.
  const points = across(90, 0, 5, 90);
  const [west, east] = [359, 1].map((h) => smoothPath(reporting(points, ends(h, h))));
  assert.ok(turn(startsAlong(west), 91) < 3, `${startsAlong(west)}`);
  assert.ok(turn(startsAlong(east), 89) < 3, `${startsAlong(east)}`);
  for (const path of [west, east]) {
    for (const p of estimated(path)) assert.ok(Math.abs(xy(p)[0]) < 0.1, `${xy(p)}`);
  }
});

test('two points alone curve only with a reported heading', () => {
  const points = [at(0, 0, 0), at(60, 4, 0)];
  assert.deepEqual(smoothPath(points), points);
  const curved = smoothPath(reporting(points, [60, 120]));
  assert.ok(estimated(curved).length > 0);
  assert.ok(Math.max(...curved.map((p) => xy(p)[1])) > 0.2);
});

test('a live trail point takes current_track only, and keeps what it got', () => {
  const trails = new Map();
  const item = (extra) => ({ hex: 'abc123', lat: 0, lon: 0, seen_pos: 0, ...extra });
  extendTrails(trails, [item({ track: 90 })], 100);
  extendTrails(trails, [item({ lon: 0.1, track: 45, current_track: 0 })], 101);
  extendTrails(trails, [item({ lon: 0.1, current_track: 180 })], 102);
  assert.deepEqual(trails.get('abc123').map((p) => p.track), [undefined, 0]);
  assert.equal('track' in trails.get('abc123')[0], false);
});
