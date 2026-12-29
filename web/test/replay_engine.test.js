import { directionOf } from '../src/direction.js';
import assert from 'node:assert/strict';
import test from 'node:test';
import {
  buildTimeline, frameAt, parseChunk, quietUntil,
} from '../src/replay/engine.js';

const flight = (hex, points, extra = {}) => ({
  id: points[0][0], hex, flight: 'TEST1', source: 'receiver', emergency: '', points, ...extra,
});
const chunk = (...flights) => parseChunk({ flights });
const timeline = (...flights) => buildTimeline([chunk(...flights)]);
const at = (line, t) => frameAt(line, t).aircraft[0];

// Northward at 360 kt: 0.1 nm, or 1/600 degree, each second.
const north = (from, to, step = 5, alt = 1000) => Array.from(
  { length: (to - from) / step + 1 },
  (_, i) => [from + i * step, 10 + (i * step) / 600, 20, alt + i * step * 10, 0],
);

test('moves between points and calculates speed and climb', () => {
  const item = at(timeline(flight('aaaaaa', north(100, 200))), 152.5);
  assert.ok(Math.abs(item.lat - (10 + 52.5 / 600)) < 1e-6);
  assert.equal(item.lon, 20);
  assert.ok(Math.abs(item.speed - 360) <= 2, `speed ${item.speed}`);
  assert.ok(Math.abs(item.vert_rate - 600) <= 64, `climb ${item.vert_rate}`);
  assert.equal(item.altitude % 25, 0);
  assert.equal(item.calculated, true);
  assert.equal('squawk' in item, false);
  assert.equal('rssi' in item, false);
  assert.equal('messages' in item, false);
});

test('a gap of more than 60 s is not bridged', () => {
  const line = timeline(flight('aaaaaa', [...north(100, 130), [200, 11, 21, 2000, 90], [205, 11.01, 21, 2000, 90]]));
  const held = at(line, 189);
  assert.equal(held.lat, 10 + 30 / 600);
  assert.equal(held.seen_pos, 59);
  assert.equal(frameAt(line, 191).aircraft.length, 0);
  assert.equal(frameAt(line, 199).aircraft.length, 0);
  assert.equal(at(line, 200).lat, 11);
});

test('a gap of exactly 60 s is flown', () => {
  const line = timeline(flight('aaaaaa', [[100, 10, 20, 1000, 0], [160, 10.1, 20, 1000, 0]]));
  assert.ok(Math.abs(at(line, 130).lat - 10.05) < 1e-4);
});

test('nothing is there before the first point', () => {
  assert.equal(frameAt(timeline(flight('aaaaaa', north(100, 130))), 99).aircraft.length, 0);
});

test('unknown altitude is not invented, ground is 0', () => {
  const line = timeline(flight('aaaaaa', [[100, 10, 20, null, null], [110, 10.01, 20, 3000, null],
    [120, 10.02, 20, null, null], [200, 10.03, 20, 0, null]]));
  assert.equal(at(line, 105).altitude, undefined);
  assert.equal(at(line, 115).altitude, 3000);
  assert.equal(at(line, 200).on_ground, true);
  assert.equal(at(line, 200).altitude, undefined);
  assert.equal(at(line, 200).speed, undefined);
  // A heading never received is not made up here; the views work it out from the trail.
  assert.equal(at(line, 105).track, undefined);
  const frame = frameAt(line, 105);
  const { deg, source } = directionOf(frame.aircraft[0], frame.trails.get('aaaaaa'));
  assert.equal(source, 'calculated');
  assert.ok(deg < 1 || deg > 359, `direction ${deg}`);
});

test('the heading turns across north the short way', () => {
  const line = timeline(flight('aaaaaa', [[100, 10, 20, 1000, 350], [110, 10.02, 20, 1000, 10]]));
  const { track } = at(line, 105);
  assert.ok(track < 1 || track > 359, `track ${track}`);
  const back = timeline(flight('aaaaaa', [[100, 10, 20, 1000, 10], [110, 10.02, 20, 1000, 350]]));
  assert.ok(Math.abs(at(back, 102.5).track - 5) < 0.01);
});

test('adjoining ranges join, repeated points counted once', () => {
  const all = north(100, 200);
  const whole = timeline(flight('aaaaaa', all));
  const joined = buildTimeline([
    chunk(flight('aaaaaa', all.slice(0, 12))),
    chunk(flight('aaaaaa', all.slice(10))),
  ]);
  assert.equal(joined.get('aaaaaa').points.length, all.length);
  for (const t of [148, 152.5, 157]) assert.deepEqual(at(joined, t), at(whole, t));
});

test('the trail ends at the aircraft and keeps 10 minutes', () => {
  const line = timeline(flight('aaaaaa', north(0, 900, 10)));
  const trail = frameAt(line, 803).trails.get('aaaaaa');
  assert.ok(trail[0].t >= 203);
  assert.equal(trail.at(-1).t, 803);
  assert.equal(trail.at(-1).lat, at(line, 803).lat);
});

test('no trail line runs ahead after a jump into a gap', () => {
  const line = timeline(flight('aaaaaa', [...north(100, 130), ...north(1000, 1030)]));
  const trail = frameAt(line, 1000).trails.get('aaaaaa');
  assert.ok(trail.every((point) => point.t <= 1000));
});

test('later flights of the same aircraft give their own callsign and emergency', () => {
  const line = timeline(
    flight('aaaaaa', north(100, 130), { flight: 'TEST1' }),
    flight('aaaaaa', north(5000, 5030), { flight: 'TEST2', emergency: 'general' }),
  );
  assert.equal(at(line, 110).flight, 'TEST1');
  assert.equal(at(line, 110).emergency, undefined);
  assert.equal(at(line, 5010).flight, 'TEST2');
  assert.equal(at(line, 5010).emergency, 'general');
});

test('quiet times end at the next aircraft', () => {
  const line = timeline(flight('aaaaaa', north(100, 130)), flight('bbbbbb', north(500, 530)));
  assert.equal(quietUntil(line, 120, 0), undefined);
  assert.equal(quietUntil(line, 170, 0), undefined);
  assert.equal(quietUntil(line, 191, 0), 500);
  assert.equal(quietUntil(line, 0, 0), 100);
  assert.equal(quietUntil(line, 600, 0), Infinity);
  assert.equal(quietUntil(buildTimeline([]), 0, 0), Infinity);
});

test('a quiet time of a minute or less is played', () => {
  const line = timeline(flight('aaaaaa', north(100, 130)), flight('bbbbbb', north(250, 280)));
  assert.equal(quietUntil(line, 195, 0), undefined);
});
