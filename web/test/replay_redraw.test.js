import assert from 'node:assert/strict';
import test from 'node:test';
import { changeOf, pixelSeconds } from '../src/replay/redraw.js';
import { statusLines } from '../src/radar/status.js';

const plane = (more) => ({
  hex: 'aaaaaa', lat: 10, lon: 20, altitude: 1000, speed: 360, track: 90, ...more,
});

test('a pixel of movement, another aircraft or a new name is drawn', () => {
  assert.equal(changeOf(undefined, [], 10), 'move');
  assert.equal(changeOf([plane()], [], 10), 'move');
  assert.equal(changeOf([plane()], [plane({ hex: 'bbbbbb' })], 10), 'move');
  assert.equal(changeOf([plane()], [plane({ lat: 10.002 })], 10), 'move');
  assert.equal(changeOf([plane()], [plane({ flight: 'TEST1' })], 10), 'move');
});

test('standing still draws nothing, and figures can wait', () => {
  assert.equal(changeOf([plane()], [plane({ seen: 30, seen_pos: 30 })], 10), '');
  assert.equal(changeOf([plane()], [plane({ lat: 10.0005 })], 10), '');
  assert.equal(changeOf([plane()], [plane({ altitude: 1025 })], 10), 'values');
  assert.equal(changeOf([plane({ track: 359 })], [plane({ track: 1 })], 10), '');
});

test('the next frame is due when the fastest has moved a pixel', () => {
  assert.equal(pixelSeconds([plane()], 20, 10), 0.05);
  assert.equal(pixelSeconds([plane({ speed: 0 })], 20, 10), Infinity);
  assert.equal(pixelSeconds([], 20, 10), Infinity);
});

test('the scope shows that it is a replay in place of the time and pressure', () => {
  const lines = statusLines({
    now: 0, range: 25, filter: { low: null, high: null }, replay: true, weather: { available: true, station: 'KXXX', altimeter: 30 },
  });
  assert.deepEqual(lines.map((line) => line.text), ['REPLAY', '25NM']);
});
