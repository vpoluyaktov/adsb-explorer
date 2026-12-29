// Which way an aircraft points when the direction is not received.
import assert from 'node:assert/strict';
import test from 'node:test';
import { createDirector, directionOf, headingOf } from '../src/direction.js';
import { directionOffset } from '../src/radar/features.js';
import { changeOf } from '../src/replay/redraw.js';
import { extendOnlineTrails, received } from '../src/online.js';

// At the equator a hundredth of a degree is 0.6 nm either way.
const point = (t, lat, lon, track) => ({
  t, lat, lon, ...(track === undefined ? {} : { track }),
});
const plane = (lat, lon, more) => ({ hex: 'aaaaaa', lat, lon, ...more });
const near = (actual, expected) => assert.ok(
  Math.abs(((actual - expected + 540) % 360) - 180) < 1, `${actual} is not ${expected}`,
);
const flown = (from, to, more) => directionOf(plane(...to, more),
  [point(100, ...from), point(110, ...to)]);

test('a received direction wins', () => {
  assert.deepEqual(flown([0, 0], [0.01, 0], { track: 149 }), { deg: 149, source: 'received' });
  assert.deepEqual(flown([0, 0], [0.01, 0], { track: 0 }), { deg: 0, source: 'received' });
});

test('without one the trail gives it, in every quadrant and across north', () => {
  for (const [to, deg] of [
    [[0.01, 0.01], 45], [[-0.01, 0.01], 135], [[-0.01, -0.01], 225], [[0.01, -0.01], 315],
    [[0.02, -0.0001], 359.7], [[0.02, 0.0001], 0.3],
  ]) {
    const result = flown([0, 0], to);
    assert.equal(result.source, 'calculated');
    near(result.deg, deg);
  }
  near(flown([0, 179.995], [0, -179.995]).deg, 90);
});

test('a trail too short, or old, or missing gives none, and never north', () => {
  assert.deepEqual(flown([0, 0], [0.001, 0]), { source: 'unknown' });
  assert.deepEqual(directionOf(plane(0, 0), undefined), { source: 'unknown' });
  assert.deepEqual(directionOf(plane(0, 0), []), { source: 'unknown' });
  assert.deepEqual(directionOf(plane(0.02, 0), [point(100, 0, 0), point(500, 0.02, 0)]),
    { source: 'unknown' });
});

test('the newest movement far enough to tell is used, past the noise', () => {
  const points = [point(100, 0, 0), point(105, 0, 0.01), point(110, 0.0001, 0.01)];
  near(directionOf(plane(0.0001, 0.01), points).deg, 89);
});

test('on the ground or standing still the last received one stays', () => {
  const still = [point(100, 0, 0, 200)];
  assert.deepEqual(directionOf(plane(0, 0, { on_ground: true }), still),
    { deg: 200, source: 'earlier' });
  // Pushed back from the gate: the nose stays where it was.
  assert.deepEqual(directionOf(plane(0.002, 0, { on_ground: true }), [point(100, 0, 0),
    point(110, 0.002, 0)], 180), { deg: 180, source: 'earlier' });
  near(directionOf(plane(0.002, 0), [point(100, 0, 0), point(110, 0.002, 0)], 180).deg, 0);
});

test('a direction that comes and goes does not turn the nose', () => {
  const director = createDirector();
  const trails = [point(100, 0, 0), point(110, -0.01, 0.01)];
  const seen = [135, undefined, 135, undefined].map((track) => headingOf(
    director.one(plane(-0.01, 0.01, { track }), trails),
  ));
  for (const deg of seen) near(deg, 135);
  // Standing, with no trail to go by.
  director.one(plane(1, 1, { hex: 'bbbbbb', track: 70 }), []);
  assert.equal(headingOf(director.one(plane(1, 1, { hex: 'bbbbbb' }), [])), 70);
});

test('what was received is forgotten when the aircraft leaves the view', () => {
  const director = createDirector();
  const trails = () => [];
  director.all([plane(0, 0, { track: 90 })], trails);
  assert.equal(headingOf(director.all([plane(0, 0)], trails)[0]), 90);
  director.all([], trails);
  assert.equal(headingOf(director.all([plane(0, 0)], trails)[0]), undefined);
});

test('nothing new to draw: the same list and the same objects', () => {
  const director = createDirector();
  const whole = [plane(0, 0, { track: 1 })];
  assert.equal(director.all(whole, () => []), whole);
  const lost = plane(0.01, 0);
  const trail = [point(100, 0, 0), point(110, 0.01, 0)];
  assert.equal(director.one(lost, trail), director.one(lost, trail));
  assert.equal(lost.heading, undefined);
});

test('online aircraft get theirs from their trail', () => {
  const store = new Map();
  const at = (lat) => received([{ hex: 'aaaaaa', lat, lon: 0 }], 0, 1000 + lat * 1000);
  for (const lat of [0, 0.01]) extendOnlineTrails(store, at(lat), 1000 + lat * 1000);
  const [item] = at(0.01);
  const drawn = createDirector().one(item, store.get('aaaaaa'));
  near(headingOf(drawn), 0);
  assert.equal(drawn.online, true);
});

test('the direction line follows the direction drawn', () => {
  const item = plane(0, 0, { heading: 90, speed: 60 });
  const [east, north] = directionOffset(item, 1);
  assert.ok(Math.abs(east - 1) < 1e-9 && Math.abs(north) < 1e-9);
  assert.equal(directionOffset(plane(0, 0, { speed: 60 }), 1), undefined);
});

test('a replay does not take a missing direction for north', () => {
  const drawn = (track) => [plane(0, 0, { track })];
  assert.equal(changeOf(drawn(undefined), drawn(undefined), 10), '');
  assert.equal(changeOf(drawn(undefined), drawn(0), 10), 'values');
  assert.equal(changeOf(drawn(1), drawn(359), 10), '');
});
