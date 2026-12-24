// All coordinates are synthetic.
import assert from 'node:assert/strict';
import { test } from 'node:test';

import {
  curtainGeometry, fillAltitudes, heightMeters, wallQuad,
} from '../src/map3d/math.js';
import { CURTAINS, parseCurtain } from '../src/prefs.js';

const chunks = (values, size) => Array.from(
  { length: values.length / size }, (_, i) => values.slice(i * size, (i + 1) * size),
);
const vertices = (values) => chunks(values, 3).map((v) => v.join());
const posts = (points, gap) => chunks(curtainGeometry(points, gap).posts, 6);

test('the curtain choice is off, selected or all; off by default', () => {
  assert.deepEqual(CURTAINS, ['off', 'selected', 'all']);
  for (const choice of CURTAINS) assert.equal(parseCurtain(choice), choice);
  // Stored by the earlier on/off switch.
  assert.equal(parseCurtain('on'), 'all');
  for (const value of [null, undefined, '', '1', 'true', 'ALL', 'x']) {
    assert.equal(parseCurtain(value), 'off', String(value));
  }
});

test('a wall quad hangs from its edge down to the ground', () => {
  const quad = wallQuad([0, 0, 100], [10, 5, 200]);
  assert.equal(quad.length, 18);
  assert.deepEqual(chunks(quad, 9).map((t) => vertices(t)), [
    ['0,0,100', '0,0,0', '10,5,0'],
    ['0,0,100', '10,5,0', '10,5,200'],
  ]);
});

test('the top follows the trail, the bottom is the ground', () => {
  const trail = [[0, 0, 100], [50, 0, 300], [50, 80, 200], [90, 90, 200]];
  const { wall } = curtainGeometry(trail, 1000);
  assert.equal(wall.length, 18 * (trail.length - 1));
  chunks(wall, 18).forEach((quad, i) => assert.deepEqual(quad, wallQuad(trail[i], trail[i + 1])));
  const top = new Set(vertices(wall).filter((v) => !v.endsWith(',0')));
  assert.deepEqual([...top], trail.map((p) => p.join()));
});

test('the wall has the exaggerated height of the trail', () => {
  const at = (exaggeration) => curtainGeometry(
    [0, 1].map((i) => [i * 100, 0, heightMeters(1000, false, exaggeration)]), 10,
  );
  for (const key of ['wall', 'posts']) {
    const heights = (values) => chunks(values, 3).map(([, , z]) => z);
    const one = heights(at(1)[key]);
    heights(at(5)[key]).forEach((z, i) => assert.ok(Math.abs(z - 5 * one[i]) < 1e-9, key));
  }
});

test('no wall for empty and one-point trails', () => {
  assert.deepEqual(curtainGeometry([], 10), { wall: [], posts: [] });
  assert.deepEqual(curtainGeometry([[0, 0, 100]], 10).wall, []);
});

test('nothing on the ground; a climb from it starts a wall', () => {
  const ground = [[0, 0, 0], [100, 0, 0], [200, 0, 0]];
  assert.deepEqual(curtainGeometry(ground, 10), { wall: [], posts: [] });
  const { wall, posts: folds } = curtainGeometry([...ground, [300, 0, 50]], 10);
  assert.deepEqual(wall, wallQuad([200, 0, 0], [300, 0, 50]));
  assert.deepEqual(folds, [300, 0, 50, 300, 0, 0]);
});

test('unknown altitude: filled from known points, or none at all', () => {
  assert.deepEqual(fillAltitudes([{ t: 1 }, { t: 2 }]), [null, null]);
  assert.deepEqual(fillAltitudes([{ t: 1 }, { t: 2, alt: 700 }, { t: 3 }]), [700, 700, 700]);
});

const line = (n, step, slope = 0) => Array.from({ length: n }, (_, i) => [i * step, i * step * slope, 100]);

test('folds stand at received points, from the trail down, and are thinned', () => {
  for (const slope of [0, 0.37, -1]) {
    const trail = line(600, 7, slope);
    const gap = 100;
    const folds = posts(trail, gap);
    const length = 599 * 7 * Math.hypot(1, slope);
    assert.ok(folds.length >= length / (3 * gap) && folds.length <= (2 * length) / gap + 2,
      `slope ${slope}: ${folds.length} folds`);
    const received = new Set(trail.map((p) => p.join()));
    folds.forEach(([x, y, z, bx, by, bz], i) => {
      assert.ok(received.has([x, y, z].join()));
      assert.deepEqual([bx, by, bz], [x, y, 0]);
      if (i) assert.ok(Math.hypot(x - folds[i - 1][0], y - folds[i - 1][1]) >= gap / 2);
    });
  }
});

test('points closer than the gap add no folds', () => {
  assert.equal(posts(line(600, 0.01), 100).length, 1);
});

test('folds stay put while the trail grows and is pruned', () => {
  const trail = line(400, 13, 0.31);
  const all = posts(trail, 100).map(String);
  const grown = posts(trail.slice(0, 250), 100).map(String);
  assert.deepEqual(grown, all.slice(0, grown.length));
  // Only the start may differ after pruning.
  const pruned = posts(trail.slice(37), 100).map(String);
  const moved = pruned.slice(2).filter((post) => !all.includes(post));
  assert.deepEqual(moved, []);
});
