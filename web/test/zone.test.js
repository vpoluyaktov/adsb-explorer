// The device is in New York and the receiver in Los Angeles, unless a test says otherwise.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import {
  emptyFilters, flightDrawing, flightsUrl, formatClock, formatWhen, rangeBounds,
} from '../src/flights.js';
import { dayIn, knownZone, zoneNote } from '../src/zone.js';

process.env.TZ = 'America/New_York';
const LA = 'America/Los_Angeles';
const NY = 'America/New_York';
const plain = (text) => text.replace(/\u00a0/g, ' ');
const today = (now, zone = LA) => rangeBounds({ range: 'today' }, new Date(now), zone).from;
const week = (now, zone = LA) => rangeBounds({ range: '7d' }, new Date(now), zone).from;

test('near midnight, today is the receiver\'s day', () => {
  // 01:30 on 10 June in New York is still 9 June in Los Angeles.
  assert.equal(today('2026-06-10T05:30:00Z'), '2026-06-09');
  assert.equal(today('2026-06-10T06:59:59Z'), '2026-06-09');
  assert.equal(today('2026-06-10T07:00:00Z'), '2026-06-10');
  assert.equal(week('2026-06-10T05:30:00Z'), '2026-06-03');
  assert.equal(today('2027-01-01T05:00:00Z'), '2026-12-31');
});

test('days stay whole over a change of the clocks', () => {
  // Clocks go forward on 8 March 2026 and back on 1 November 2026.
  assert.equal(week('2026-03-10T07:30:00Z'), '2026-03-04');
  assert.equal(week('2026-03-14T06:30:00Z'), '2026-03-07');
  assert.equal(week('2026-11-04T08:30:00Z'), '2026-10-29');
  assert.equal(today('2026-03-08T07:59:00Z'), '2026-03-07');
  assert.equal(today('2026-03-08T08:00:00Z'), '2026-03-08');
  assert.equal(today('2026-11-01T06:59:00Z'), '2026-10-31');
  assert.equal(today('2026-11-02T07:59:00Z'), '2026-11-01');
  assert.equal(dayIn(new Date('2026-03-08T20:00:00Z'), LA, -1), '2026-03-07');
});

test('custom days go as they are, and reach the query', () => {
  const custom = { range: 'custom', from: '2026-03-07', to: '2026-03-08' };
  const now = new Date('2026-03-09T12:00:00Z');
  assert.deepEqual(rangeBounds(custom, now, LA), { from: '2026-03-07', to: '2026-03-08' });
  assert.deepEqual(rangeBounds({ range: 'custom', from: '2026-03', to: '' }, now, LA), {});
  assert.deepEqual(rangeBounds({ range: 'all' }, now, LA), {});
  const url = flightsUrl({ ...emptyFilters(), ...custom }, '', now, LA);
  assert.match(url, /from=2026-03-07&to=2026-03-08/);
});

test('times are written as the receiver\'s clock shows them', () => {
  const at = '2026-01-01T06:05:00Z';
  assert.equal(plain(formatClock(at, 'en-US', LA)), '10:05 PM');
  assert.equal(plain(formatClock(at, 'en-US')), '1:05 AM');
  // Still last year there, so the year shows.
  assert.equal(plain(formatWhen(at, 'en-US', new Date('2026-06-01T00:00:00Z'), LA)),
    'Dec 31, 2025, 10:05 PM');
  assert.equal(plain(formatWhen(at, 'en-US', new Date('2025-12-31T12:00:00Z'), LA)),
    'Dec 31, 10:05 PM');
  const track = [{ t: Date.parse(at) / 1000 }, { t: Date.parse(at) / 1000 + 600 }];
  assert.deepEqual(flightDrawing(1, track, '', 'en-US', LA).ends.map((end) => plain(end.text)),
    ['Start 10:05 PM', 'End 10:15 PM']);
});

test('the zone is named only when the device\'s clock differs', () => {
  const now = new Date('2026-06-10T12:00:00Z');
  assert.equal(zoneNote(LA, now), 'Times are Pacific Time');
  assert.equal(zoneNote(NY, now), '');
  assert.equal(zoneNote('America/Toronto', now), '');
  assert.equal(zoneNote(undefined, now), '');
});

test('in the same zone days and times are the device\'s own', () => {
  const now = new Date('2026-06-10T03:30:00Z');
  assert.equal(today(now, NY), '2026-06-09');
  assert.equal(formatClock(now, 'en-US', NY), formatClock(now, 'en-US'));
});

test('an unknown zone name falls back to the device', () => {
  assert.equal(knownZone(LA), LA);
  for (const name of [undefined, null, '', 'Mars/Olympus', 5, {}]) {
    assert.equal(knownZone(name), undefined, String(name));
  }
  const now = new Date(2026, 0, 15, 14, 30);
  assert.equal(rangeBounds({ range: 'today' }, now, knownZone('x/y')).from,
    new Date(2026, 0, 15).toISOString());
});
