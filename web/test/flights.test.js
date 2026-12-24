import assert from 'node:assert/strict';
import { test } from 'node:test';

import {
  appendPage, emergencyText, emptyFilters, filterCount, filterError, flightDrawing, flightsUrl,
  formatAltitudes, formatDistances, formatDuration, formatWhen, isFiltered, PAGE_SIZE, rangeBounds,
} from '../src/flights.js';
import { flipsLeft } from '../src/labels.js';
import { typeName } from '../src/lookup.js';

const params = (url) => Object.fromEntries(new URLSearchParams(url.split('?')[1]));
const now = new Date(2026, 0, 15, 13, 30);
const local = (...parts) => new Date(...parts).toISOString();

test('empty filters ask for the first page only', () => {
  assert.equal(flightsUrl(emptyFilters(), '', now), `api/flights?limit=${PAGE_SIZE}`);
  assert.equal(isFiltered(emptyFilters()), false);
  assert.equal(filterCount(emptyFilters()), 0);
});

test('every filter reaches the query', () => {
  const filters = {
    ...emptyFilters(), q: ' test 1&x ', minAlt: 0, maxAlt: 35000, minNm: 12.5, emergency: true,
  };
  assert.deepEqual(params(flightsUrl(filters, 'abc', now)), {
    q: 'test 1&x', min_alt: '0', max_alt: '35000', min_nm: '12.5', emergency: '1', cursor: 'abc',
    limit: String(PAGE_SIZE),
  });
  assert.equal(filterCount(filters), 4);
  assert.equal(isFiltered(filters), true);
});

test('periods are days of this device, inclusive', () => {
  assert.deepEqual(rangeBounds({ range: 'all' }, now), {});
  assert.deepEqual(rangeBounds({ range: 'today' }, now), { from: local(2026, 0, 15) });
  assert.deepEqual(rangeBounds({ range: '7d' }, now), { from: local(2026, 0, 9) });
  assert.deepEqual(rangeBounds({ range: 'custom', from: '2026-01-31', to: '2026-01-31' }, now), {
    from: local(2026, 0, 31), to: local(2026, 0, 31, 23, 59, 59),
  });
});

test('a custom period may be open or unfinished', () => {
  assert.deepEqual(rangeBounds({ range: 'custom', from: '', to: '' }, now), {});
  assert.deepEqual(rangeBounds({ range: 'custom', from: '2026-01', to: '2026-01-02' }, now),
    { to: local(2026, 0, 2, 23, 59, 59) });
  assert.equal(isFiltered({ ...emptyFilters(), range: 'custom' }), false);
});

test('filters that cannot match are reported', () => {
  assert.equal(filterError(emptyFilters()), '');
  assert.equal(filterError({ ...emptyFilters(), minAlt: 100, maxAlt: 100 }), '');
  assert.notEqual(filterError({ ...emptyFilters(), minAlt: 200, maxAlt: 100 }), '');
  assert.notEqual(filterError({
    ...emptyFilters(), range: 'custom', from: '2026-01-02', to: '2026-01-01',
  }), '');
});

test('a flight already listed is not added again', () => {
  assert.deepEqual(appendPage([{ id: 2 }, { id: 1 }], [{ id: 1 }, { id: 0 }]).map((f) => f.id),
    [2, 1, 0]);
  assert.deepEqual(appendPage([], []), []);
});

test('durations, from nothing to hours', () => {
  const flight = (seconds) => ({
    first: '2026-01-01T12:00:00Z',
    last: new Date(Date.parse('2026-01-01T12:00:00Z') + seconds * 1000).toISOString(),
  });
  assert.equal(formatDuration(flight(0)), '0 s');
  assert.equal(formatDuration(flight(59)), '59 s');
  assert.equal(formatDuration(flight(570)), '10 min');
  assert.equal(formatDuration(flight(3900)), '1 h 5 min');
});

test('unknown and single values need no range', () => {
  assert.equal(formatAltitudes({}), '–');
  assert.equal(formatAltitudes({ min_alt: 3900, max_alt: 35000 }), '3900–35000 ft');
  assert.equal(formatAltitudes({ min_alt: 0, max_alt: 0 }), '0 ft');
  assert.equal(formatDistances({ min_nm: 13.9, max_nm: 23.7 }), '13.9–23.7 nm');
  assert.equal(formatDistances({ max_nm: 5 }), '5.0 nm');
  assert.equal(emergencyText({ emergency: '' }), '');
  assert.equal(emergencyText({ emergency: 'radio_failure' }), 'radio failure');
});

test('a drawing marks both ends of a track', () => {
  const track = [{ t: 1767268800, lat: 10, lon: 20 }, { t: 1767269100, lat: 11, lon: 21 }];
  const drawing = flightDrawing(7, track, '#006cfc', 'en-US');
  assert.deepEqual(drawing.ends.map((end) => [end.kind, end.point]),
    [['start', track[0]], ['end', track[1]]]);
  assert.match(drawing.ends[0].text, /^Start \d/);
  assert.equal(flightDrawing(7, track.slice(0, 1), '').ends.length, 2);
  assert.deepEqual(flightDrawing(7, [], '').ends, []);
  assert.deepEqual(flightDrawing(7, undefined, '').points, []);
});

test('a custom day covers its whole length when clocks change', () => {
  // Holds in any device time zone; run with TZ set to exercise 23 and 25 hour days.
  for (const day of ['2026-03-08', '2026-11-01', '2026-09-06']) {
    const { from, to } = rangeBounds({ range: 'custom', from: day, to: day }, now);
    for (const time of [new Date(from), new Date(to)]) {
      assert.equal(time.getDate(), Number(day.slice(8)), `${day}: ${time}`);
    }
    assert.notEqual(new Date(Date.parse(to) + 1000).getDate(), Number(day.slice(8)));
    assert.notEqual(new Date(Date.parse(from) - 1000).getDate(), Number(day.slice(8)));
  }
});

test('blank and non-numeric input is not sent', () => {
  const filters = { ...emptyFilters(), q: '   ', minAlt: 'abc', maxAlt: null, minNm: Infinity };
  assert.equal(flightsUrl(filters, '', now), `api/flights?limit=${PAGE_SIZE}`);
  assert.equal(filterCount(filters), 0);
});

test('a date names its year only when it is not this one', () => {
  const at = new Date(2025, 5, 15, 12, 0).toISOString();
  assert.doesNotMatch(formatWhen(at, 'en-US', new Date(2025, 11, 31)), /2025/);
  assert.match(formatWhen(at, 'en-US', new Date(2026, 0, 1)), /2025/);
});

test('an end label changes sides only where the right has no room', () => {
  const size = { width: 100, height: 20 };
  assert.equal(flipsLeft({ x: 100, y: 50 }, size, 390, 9), false);
  assert.equal(flipsLeft({ x: 300, y: 50 }, size, 390, 9), true);
  assert.equal(flipsLeft({ x: 400, y: 50 }, size, 390, 9), false);
});

test('a stored type stands in only where the lookup names none', () => {
  assert.equal(typeName({}, 'B39M'), 'B39M');
  assert.equal(typeName({ icao_type: 'A320' }, 'B39M'), 'A320');
  assert.equal(typeName({}), '–');
});
