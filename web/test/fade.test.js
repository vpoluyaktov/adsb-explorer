import assert from 'node:assert/strict';
import { test } from 'node:test';
import { trailRuns } from '../src/join.js';
import { FADE_END, fadeAlong } from '../src/map3d/fade.js';
import { curtainGeometry, quadFade } from '../src/map3d/math.js';

const close = (a, b) => assert.ok(Math.abs(a - b) < 1e-9, `${a} is not ${b}`);
const all = (values, expected) => {
  assert.equal(values.length, expected.length);
  values.forEach((value, i) => close(value, expected[i]));
};
const at = (share) => FADE_END + (1 - FADE_END) * share;

test('a track fades evenly by distance, from its start to its end', () => {
  assert.ok(FADE_END >= 0.1 && FADE_END <= 0.25);
  all(fadeAlong([]), []);
  all(fadeAlong([[0, 0]]), [1]);
  all(fadeAlong([[0, 0], [3, 4]]), [FADE_END, 1]);
  all(fadeAlong([[0, 0], [1, 0], [4, 0]]), [at(0), at(0.25), 1]);
  // Duplicates take the same value; a track without length is not faded.
  all(fadeAlong([[0, 0], [2, 0], [2, 0], [4, 0]]), [at(0), at(0.5), at(0.5), 1]);
  all(fadeAlong([[1, 1], [1, 1]]), [1, 1]);
});

test('parts of both sources are one track, without a step where they join', () => {
  const trail = Array.from({ length: 6 }, (_, i) => ({
    t: i * 5, lat: 10, lon: 20 + i * 0.01, alt: 3000, online: i < 3,
  }));
  const points = trailRuns(trail).flatMap((run) => run.points);
  const fades = fadeAlong(points.map((p) => [p.lon, p.lat]));
  assert.ok(trailRuns(trail).length > 1);
  close(fades[0], FADE_END);
  close(fades.at(-1), 1);
  points.forEach((point, i) => {
    if (i && point === points[i - 1]) close(fades[i], fades[i - 1]);
    if (i) assert.ok(fades[i] >= fades[i - 1]);
  });
});

test('the curtain and its folds carry the fade of their points', () => {
  const point = (x, share) => [x, 0, 100, false, share];
  const { wall, wallFade, postFade } = curtainGeometry([point(0, 0.2), point(50, 0.6), point(100, 1)], 40);
  assert.equal(wallFade.length, wall.length / 3);
  assert.deepEqual(wallFade, [...quadFade(0.2, 0.6), ...quadFade(0.6, 1)]);
  assert.deepEqual(postFade, [0.2, 0.2, 0.6, 0.6, 1, 1]);
});
