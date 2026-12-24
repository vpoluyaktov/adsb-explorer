// All names and coordinates are synthetic.
import assert from 'node:assert/strict';
import { test } from 'node:test';

import { barHeights, formatDay } from '../src/history.js';
import {
  circleBounds, distanceNm, extendTrails, fitRadiusNm, mergeTrails, visibleTrails,
} from '../src/lib.js';
import { airportCode, airportPlace, lookupUrl, typeName } from '../src/lookup.js';

test('lookup URL accepts only valid input and stays relative', () => {
  assert.equal(lookupUrl('abc123', 'TEST123'), 'api/lookup/abc123?callsign=TEST123');
  assert.equal(lookupUrl('ABC123'), 'api/lookup/ABC123');
  for (const callsign of ['', 'A', 'TOOLONG99', 'abc1', 'AB C', 'AB&x=1', undefined]) {
    assert.equal(lookupUrl('abc123', callsign), 'api/lookup/abc123', String(callsign));
  }
  for (const hex of ['~abc12', '~abc123', 'abc12', 'abc1234', '../x', '', undefined]) {
    assert.equal(lookupUrl(hex, 'TEST123'), undefined, String(hex));
  }
});

test('missing values are never invented', () => {
  assert.equal(airportCode({ iata: 'AAA', icao: 'KAAA' }), 'AAA');
  assert.equal(airportCode({ icao: 'KAAA' }), 'KAAA');
  assert.equal(airportCode(undefined), '–');
  assert.equal(airportPlace({ name: 'Example Intl' }), 'Example Intl');
  assert.equal(airportPlace({}), '–');
  assert.equal(typeName({}), '–');
  assert.equal(typeName({ icao_type: 'B39M' }), 'B39M');
  assert.equal(typeName({ manufacturer: 'Boeing', type: '737', icao_type: 'B39M' }), 'Boeing 737 (B39M)');
});

test('bar heights are percentages of the busiest day', () => {
  const days = (...counts) => counts.map((aircraft) => ({ aircraft }));
  assert.deepEqual(barHeights([]), []);
  assert.deepEqual(barHeights(days(0, 0)), [0, 0]);
  assert.deepEqual(barHeights(days(7)), [100]);
  assert.deepEqual(barHeights(days(1000, 500, 1, 0)), [100, 50, 3, 0]);
});

test('a history day is not shifted by the time zone', () => {
  for (const zone of ['Pacific/Honolulu', 'UTC', 'Pacific/Kiritimati']) {
    process.env.TZ = zone;
    assert.equal(formatDay('2026-01-31', 'en-US'), 'Jan 31', zone);
  }
});

test('only aircraft on the map show a trail', () => {
  const trails = new Map([['a1', [1]], ['gone', [2]], ['nopos', [3]]]);
  const shown = visibleTrails(trails, [{ hex: 'a1', lat: 0, lon: 0 }, { hex: 'nopos' }, { hex: 'new', lat: 1, lon: 1 }]);
  assert.deepEqual([...shown], [['a1', [1]]]);
  assert.equal(trails.size, 3);
});

test('auto zoom radius: the record distance, at least 5 nm', () => {
  for (const none of [undefined, null, 0, -1, NaN]) assert.equal(fitRadiusNm(none), undefined, String(none));
  assert.equal(fitRadiusNm(0.5), 5);
  assert.equal(fitRadiusNm(5), 5);
  assert.equal(fitRadiusNm(142.3), 142.3);
});

test('the bounds enclose the circle', () => {
  for (const center of [{ lat: 0, lon: 0 }, { lat: 60, lon: 179.9 }]) {
    const [[south, west], [north, east]] = circleBounds(center, 60);
    const near = (a, b) => assert.ok(Math.abs(a - b) < 0.05, `${a} vs ${b}`);
    near(distanceNm(center, { lat: north, lon: center.lon }), 60);
    near(distanceNm(center, { lat: south, lon: center.lon }), 60);
    assert.ok(distanceNm(center, { lat: center.lat, lon: east }) >= 59.95);
    near(center.lon - west, east - center.lon);
  }
});

test('a lost and returned aircraft has its old trail, joined to the new part', () => {
  const at = (lat) => [{ hex: 'a1', lat, lon: 0 }];
  const trails = new Map();
  extendTrails(trails, at(1), 100);
  extendTrails(trails, at(2), 101);
  for (const gone of [[], [{ hex: 'a1' }]]) {
    extendTrails(trails, gone, 200);
    assert.equal(visibleTrails(trails, gone).size, 0);
    assert.deepEqual(trails.get('a1').map((p) => p.lat), [1, 2]);
  }
  extendTrails(trails, at(3), 400);
  assert.deepEqual(visibleTrails(trails, at(3)).get('a1').map((p) => p.lat), [1, 2, 3]);
  // The server's copy and the local one give the same trail.
  const merged = mergeTrails({ a1: [{ t: 100, lat: 1, lon: 0 }, { t: 101, lat: 2, lon: 0 }] },
    new Map([['a1', [{ t: 400, lat: 3, lon: 0 }]]]), 400);
  assert.deepEqual(merged.get('a1'), trails.get('a1'));
});
