import assert from 'node:assert/strict';
import test from 'node:test';
import {
  instant, quickChoices, rangeOf, wholeDay,
} from '../src/replay/chooser.js';

const NY = 'America/New_York';
const at = (ms) => new Date(ms).toISOString();
const hours = (choice, zone = NY) => {
  const range = rangeOf(choice, zone);
  return (range.to - range.from) / 3600;
};

test('days with a clock change are whole days', () => {
  assert.equal(hours(wholeDay('2026-03-08')), 23);
  assert.equal(hours(wholeDay('2026-11-01')), 25);
  assert.equal(hours(wholeDay('2026-06-01')), 24);
});

test('a skipped time moves on, a repeated one covers both', () => {
  assert.equal(at(instant('2026-03-08', '02:30', NY)), '2026-03-08T07:30:00.000Z');
  assert.equal(at(instant('2026-11-01', '01:30', NY)), '2026-11-01T05:30:00.000Z');
  assert.equal(at(instant('2026-11-01', '01:30', NY, true)), '2026-11-01T06:30:00.000Z');
  assert.equal(hours({ day: '2026-11-01', from: '01:00', to: '02:00' }), 2);
});

test('a range needs an end after its start', () => {
  assert.equal(rangeOf({ day: '2026-06-01', from: '10:00', to: '10:00' }, NY), undefined);
  assert.equal(rangeOf({ day: '2026-06-01', from: '10:00', to: '09:00' }, NY), undefined);
  assert.equal(rangeOf({ day: '2026-06-01', from: '', to: '09:00' }, NY), undefined);
  assert.equal(hours({ day: '2026-06-01', from: '23:30', to: '00:30' }), 1);
});

test('quick choices are those with data', () => {
  const now = Date.parse('2026-06-02T04:20:00Z');
  const names = (days) => quickChoices(days, NY, now).map((choice) => choice.name);
  assert.deepEqual(names(['2026-06-02', '2026-06-01']), ['Last hour', 'Today', 'Yesterday']);
  assert.deepEqual(names(['2026-06-01']), ['Last hour', 'Yesterday']);
  assert.deepEqual(names([]), []);
  const [last] = quickChoices(['2026-06-01'], NY, now);
  assert.deepEqual([last.day, last.from, last.to], ['2026-06-01', '23:20', '00:21']);
  assert.equal(hours(last), 61 / 60);
});
