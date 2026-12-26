import assert from 'node:assert/strict';
import { test } from 'node:test';
import { distanceNm } from '../src/lib.js';
import {
  carriedForward, closePairs, DEFAULTS, gapText, keepWithin, nearestByHex, noticeText, parseSettings,
} from '../src/proximity.js';
import { tagLines } from '../src/radar/tags.js';

const plane = (hex, lat, lon = 20, more = {}) => ({
  hex, lat, lon, altitude: 5000, seen_pos: 0, ...more,
});
const NM = 1 / 60;
const keys = (pairs) => pairs.map((p) => p.key);

test('a pair is close strictly below both limits', () => {
  const a = plane('a', 10);
  const b = plane('b', 10 + NM);
  const nm = distanceNm(a, b);
  const at = (limit, feet) => closePairs([a, { ...b, altitude: 5000 + feet }],
    { on: true, nm: limit, feet: 1000 }).length;
  assert.equal(at(nm, 0), 0);
  assert.equal(at(nm + 1e-9, 0), 1);
  assert.equal(at(3, 999), 1);
  assert.equal(at(3, 1000), 0);
  assert.equal(closePairs([a, b], { ...DEFAULTS, on: false }).length, 0);
});

test('a pair ends only above 1.1 times a limit', () => {
  const a = plane('a', 10);
  const b = plane('b', 10 + NM);
  const nm = distanceNm(a, b);
  const held = new Set(['a|b']);
  const at = (limit, feet) => closePairs([a, { ...b, altitude: 5000 + feet }],
    { on: true, nm: limit, feet: 1000 }, held).length;
  assert.equal(at(nm / 1.1 + 1e-9, 0), 1);
  assert.equal(at(nm / 1.1 - 1e-6, 0), 0);
  assert.equal(at(3, 1100), 1);
  assert.equal(at(3, 1101), 0);
});

test('ground, stale, unknown altitude or position, and the same hex make no pair', () => {
  const a = plane('a', 10);
  const none = (b) => assert.deepEqual(closePairs([a, b], DEFAULTS), [], JSON.stringify(b));
  none(plane('b', 10, 20, { on_ground: true }));
  none(plane('b', 10, 20, { seen_pos: 15.1 }));
  none(plane('b', 10, 20, { altitude: undefined }));
  none(plane('b', undefined));
  none(plane('a', 10));
  assert.equal(closePairs([a, plane('b', 10, 20, { seen_pos: 15 })], DEFAULTS).length, 1);
});

test('positions are carried forward along track at speed', () => {
  const moving = plane('a', 10, 20, { seen_pos: 10, speed: 360, track: 0 });
  assert.ok(Math.abs(distanceNm(moving, carriedForward(moving)) - 1) < 0.01);
  assert.deepEqual(carriedForward({ ...moving, speed: undefined }), { lat: 10, lon: 20 });
  assert.deepEqual(carriedForward({ ...moving, track: undefined }), { lat: 10, lon: 20 });
  // Seen ten seconds ago one mile apart, meanwhile flown together.
  const other = plane('b', 10 + NM);
  assert.ok(closePairs([moving, other], { on: true, nm: 0.5, feet: 1000 }).length);
});

test('pairs across longitude 180', () => {
  const east = plane('a', 10, 179.995);
  const west = plane('b', 10, -179.995);
  assert.equal(closePairs([east, west], DEFAULTS).length, 1);
  const moving = plane('c', 10, 179.999, { seen_pos: 10, speed: 360, track: 90 });
  assert.ok(carriedForward(moving).lon < -179.9);
});

test('three aircraft give two or three pairs, closest first; a lost one ends its pairs', () => {
  const chain = [plane('a', 10), plane('b', 10 + 2 * NM), plane('c', 10 + 4.5 * NM)];
  assert.deepEqual(keys(closePairs(chain, DEFAULTS)), ['a|b', 'b|c']);
  const tight = [plane('a', 10), plane('b', 10 + NM), plane('c', 10 + 2.5 * NM)];
  const pairs = closePairs(tight, DEFAULTS);
  assert.deepEqual(keys(pairs), ['a|b', 'b|c', 'a|c']);
  assert.deepEqual(keys(closePairs(tight.slice(0, 2), DEFAULTS, new Set(keys(pairs)))), ['a|b']);
  assert.equal(nearestByHex(pairs).get('c'), pairs[1].nm);
  assert.match(noticeText(pairs), /^a and b close: 1\.0\snm, 0\sft \+2$/);
  assert.equal(gapText({ nm: 1.44, feet: 310 }), '1.4 nm · 300 ft');
});

test('200 aircraft take no noticeable time', () => {
  const many = Array.from({ length: 200 }, (_, i) => plane(`h${i}`,
    10 + ((i * 37) % 200) / 100, 20 + ((i * 91) % 200) / 100, { speed: 300, track: i, seen_pos: 1 }));
  // The fastest round, so that a busy machine does not fail it.
  const rounds = Array.from({ length: 20 }, () => {
    const started = performance.now();
    closePairs(many, { on: true, nm: 10, feet: 2000 });
    return performance.now() - started;
  });
  assert.ok(Math.min(...rounds) < 20);
});

test('damaged stored settings fall back to the defaults', () => {
  for (const text of [null, '', '{', '5', '"off"', '{"nm":4,"feet":"500","on":"no"}']) {
    assert.deepEqual(parseSettings(text), DEFAULTS, String(text));
  }
  assert.deepEqual(parseSettings('{"on":false,"nm":0.5,"feet":2000}'),
    { on: false, nm: 0.5, feet: 2000 });
});

test('the radar writes CA after the callsign and any emergency code, also for VFR', () => {
  const item = { hex: 'a', flight: 'TEST1', squawk: '1200', altitude: 5000, speed: 100 };
  assert.deepEqual(tagLines(item, { near: true }), ['TEST1 CA', '050 10']);
  assert.deepEqual(tagLines({ ...item, emergency: 'general' }, { near: true })[0], 'TEST1 EM CA');
  assert.equal(tagLines(item).length, 1);
});

test('a gap label at the edge is moved inside, one off the picture is left there', () => {
  assert.equal(keepWithin(388, 100, 390), 336);
  assert.equal(keepWithin(2, 100, 390), 54);
  assert.equal(keepWithin(500, 100, 390), 500);
});
