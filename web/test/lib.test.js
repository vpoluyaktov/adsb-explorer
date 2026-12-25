// All coordinates are synthetic.
import assert from 'node:assert/strict';
import { test } from 'node:test';

import * as lib from '../src/lib.js';

const close = (actual, expected, tolerance = 0.1) => assert.ok(
  Math.abs(actual - expected) <= tolerance, `${actual} is not within ${tolerance} of ${expected}`,
);
const at = (lat, lon, extra = {}) => ({ hex: 'a1', lat, lon, ...extra });
const point = (t, lat, lon = 0) => ({ t, lat, lon });

test('distance in nautical miles', () => {
  close(lib.distanceNm(at(0, 0), at(1, 0)), 60.04);
  close(lib.distanceNm(at(0, 179.5), at(0, -179.5)), 60.04);
  close(lib.distanceNm(at(0, 0), at(0, 180)), 10807, 1);
  close(lib.distanceNm(at(90, 0), at(-90, 0)), 10807, 1);
  assert.equal(lib.distanceNm(at(10, 20), at(10, 20)), 0);
  for (const [from, to] of [[undefined, at(0, 0)], [null, at(0, 0)], [at(0, 0), {}], [{ lat: 1 }, at(0, 0)]]) {
    assert.equal(lib.distanceNm(from, to), undefined);
    assert.equal(lib.bearingDeg(from, to), undefined);
  }
});

test('initial bearing stays in [0, 360)', () => {
  for (const [to, expected] of [[at(1, 0), 0], [at(0, 1), 90], [at(-1, 0), 180], [at(0, -1), 270]]) {
    close(lib.bearingDeg(at(0, 0), to), expected);
  }
  close(lib.bearingDeg(at(0, 179.5), at(0, -179.5)), 90);
});

test('formatting shows unknown as a dash and keeps zero', () => {
  const formatters = ['formatSpeed', 'formatDegrees', 'formatVertRate', 'formatDistance',
    'formatSignal', 'formatSeen', 'formatText'];
  for (const name of formatters) {
    for (const value of [undefined, null]) assert.equal(lib[name](value), '–', name);
    assert.notEqual(lib[name](0), '–', name);
  }
  assert.equal(lib.formatAltitude({}), '–');
  assert.equal(lib.formatAltitude({ altitude: 0 }), '0 ft');
  assert.equal(lib.formatAltitude({ on_ground: true }), 'ground');
  assert.equal(lib.formatPosition({ lat: 1 }), '–');
  assert.equal(lib.formatPosition(at(0, -20.123456)), '0.0000, -20.1235');
  assert.equal(lib.formatDegrees(359.7), '0°');
  assert.equal(lib.formatVertRate(640), '+640 ft/min');
  assert.equal(lib.formatVertRate(-640), '-640 ft/min');
  assert.equal(lib.formatVertRate(0), '0 ft/min');
  assert.equal(lib.label({ hex: 'a1' }), 'a1');
  assert.equal(lib.label({ hex: 'a1', flight: 'TEST1' }), 'TEST1');
  for (const emergency of ['hijack', 'radio_failure', 'general']) {
    assert.ok(lib.emergencyMeaning({ emergency }), emergency);
  }
});

test('default sort and toggling', () => {
  assert.deepEqual(lib.defaultSort({ lat: 0, lon: 0 }), { key: 'distance', direction: 1 });
  assert.deepEqual(lib.defaultSort(undefined), { key: 'callsign', direction: 1 });
  const once = lib.toggleSort({ key: 'distance', direction: 1 }, 'speed');
  assert.deepEqual(once, { key: 'speed', direction: 1 });
  assert.deepEqual(lib.toggleSort(once, 'speed'), { key: 'speed', direction: -1 });
});

const fleet = [
  { hex: 'unknown' },
  { hex: 'far', flight: 'CCC', altitude: 30000, speed: 450, squawk: '2000', seen: 5, lat: 3, lon: 0 },
  { hex: 'near', flight: 'AAA', altitude: 1000, speed: 90, squawk: '1000', seen: 0, lat: 1, lon: 0 },
  { hex: 'ground', flight: 'BBB', on_ground: true, speed: 0, squawk: '1500', seen: 1, lat: 2, lon: 0 },
];
const order = (list, key, direction) => lib
  .sortAircraft(list, { key, direction }, { lat: 0, lon: 0 }).map((item) => item.hex);

test('sorting: unknown values are last in both directions', () => {
  const ascending = {
    altitude: ['ground', 'near', 'far'],
    speed: ['ground', 'near', 'far'],
    distance: ['near', 'ground', 'far'],
    squawk: ['near', 'ground', 'far'],
    seen: ['near', 'ground', 'far'],
  };
  for (const [key, known] of Object.entries(ascending)) {
    assert.deepEqual(order(fleet, key, 1), [...known, 'unknown'], `${key} ascending`);
    assert.deepEqual(order(fleet, key, -1), [...known].reverse().concat('unknown'), `${key} descending`);
  }
  // Every aircraft has a callsign or a hex.
  assert.deepEqual(order(fleet, 'callsign', 1), ['near', 'ground', 'far', 'unknown']);
});

test('sorting: emergencies are pinned to the top in either direction', () => {
  const list = [...fleet, { hex: 'mayday', squawk: '7700', emergency: 'general' }];
  for (const direction of [1, -1]) {
    for (const key of ['callsign', 'altitude', 'speed', 'distance', 'squawk', 'seen']) {
      assert.equal(order(list, key, direction)[0], 'mayday', `${key} ${direction}`);
    }
  }
});

test('sorting: stable tie-break, input untouched, trivial lists', () => {
  const tied = [{ hex: 'b', speed: 1 }, { hex: 'a', speed: 1 }];
  assert.deepEqual(order(tied, 'speed', -1), ['a', 'b']);
  assert.deepEqual(tied.map((item) => item.hex), ['b', 'a']);
  assert.deepEqual(order([], 'speed', 1), []);
  assert.deepEqual(order([{ hex: 'a' }], 'distance', 1), ['a']);
});

test('trails: a point only when the position changes', () => {
  const trails = new Map();
  lib.extendTrails(trails, [{ hex: 'nopos' }], 100);
  assert.equal(trails.size, 0);
  lib.extendTrails(trails, [at(1, 1, { altitude: 500 })], 100);
  lib.extendTrails(trails, [at(1, 1)], 101);
  lib.extendTrails(trails, [at(2, 1, { on_ground: true })], 102);
  lib.extendTrails(trails, [at(3, 1)], 103);
  assert.deepEqual(trails.get('a1'), [
    { t: 100, lat: 1, lon: 1, alt: 500 },
    { t: 102, lat: 2, lon: 1, alt: 0 },
    { t: 103, lat: 3, lon: 1 },
  ]);
});

test('trails: 10 minute and 600 point limits', () => {
  assert.equal(lib.TRAIL_MAX_AGE_S, 600);
  assert.equal(lib.TRAIL_MAX_POINTS, 600);
  const trails = new Map([['a1', [point(0, 1), point(60, 2)]]]);
  lib.pruneTrails(trails, 600);
  assert.equal(trails.get('a1').length, 2);
  lib.pruneTrails(trails, 601);
  assert.deepEqual(trails.get('a1'), [point(60, 2)]);
  lib.extendTrails(trails, [], 661);
  assert.equal(trails.size, 0);

  for (let i = 0; i <= 600; i += 1) lib.extendTrails(trails, [at(i / 100, 0)], 1000 + i / 2);
  assert.equal(trails.get('a1').length, 600);
  assert.equal(trails.get('a1')[0].lat, 0.01);
});

test('merging loaded and local trails', () => {
  const loaded = { a1: [point(100, 1), point(101, 2)], old: [point(0, 1)] };
  const local = new Map([['a1', [point(101, 2), point(102, 3)]], ['new', [point(102, 1)]]]);
  const merged = lib.mergeTrails(loaded, local, 700);
  assert.deepEqual(merged.get('a1'), [point(100, 1), point(101, 2), point(102, 3)]);
  assert.deepEqual(merged.get('new'), [point(102, 1)]);
  assert.equal(merged.has('old'), false);
  assert.equal(loaded.a1.length, 2, 'input modified');
  assert.equal(lib.mergeTrails({}, new Map(), 0).size, 0);
});

test('trails: points are stamped now - seen_pos in whole seconds', () => {
  for (const [seenPos, now, expected] of [[3, 100, 97], [0.4, 100, 99], [0, 100.9, 100], [undefined, 100, 100]]) {
    const trails = new Map();
    lib.extendTrails(trails, [at(1, 1, { seen_pos: seenPos })], now);
    assert.equal(trails.get('a1')[0].t, expected, `seen_pos ${seenPos} at ${now}`);
  }
});

// A position received while /api/trails was loading must not be appended again
// behind the newer points the server already has.
test('merging does not backtrack when the position age is over a second', () => {
  const loaded = { a1: [point(97, 1), point(98, 2)] };
  const local = new Map();
  lib.extendTrails(local, [at(1, 0, { seen_pos: 3 })], 100);
  const merged = lib.mergeTrails(loaded, local, 101);
  assert.deepEqual(merged.get('a1').map((p) => p.lat), [1, 2]);
});

test('climb rounds to 50 and calls less than 100 ft/min level', () => {
  const text = (rate, more) => lib.climb({ vert_rate: rate, ...more })?.text;
  assert.equal(text(1216), '↑ 1200 fpm');
  assert.equal(text(-832), '↓ 850 fpm');
  assert.equal(text(2850), '↑ 2850 fpm');
  for (const rate of [0, 64, -64, 99, -99]) assert.equal(text(rate), 'level', String(rate));
  assert.equal(text(100), '↑ 100 fpm');
  assert.equal(text(-100), '↓ 100 fpm');
  for (const rate of [undefined, null, NaN]) assert.equal(text(rate), undefined);
  assert.equal(text(640, { on_ground: true }), undefined);
  assert.equal(lib.climb({ vert_rate: 1200 }).spoken, 'climbing 1200 feet per minute');
  assert.equal(lib.climb({ vert_rate: -850 }).spoken, 'descending 850 feet per minute');
});
