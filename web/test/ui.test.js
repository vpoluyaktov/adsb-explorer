import assert from 'node:assert/strict';
import { test } from 'node:test';

import {
  BANDS, EMERGENCY_COLOR, GROUND_COLOR, UNKNOWN_COLOR, aircraftColor, altitudeColor, trailSegments,
} from '../src/altitude.js';
import { STOPS, nextStop, settleStop, stopHeights } from '../src/sheet.js';

const band = (label) => BANDS.find((b) => b.label === label).color;

test('altitude colours change at the band limits', () => {
  assert.equal(altitudeColor(1999), band('0'));
  assert.equal(altitudeColor(2000), band('2k'));
  assert.equal(altitudeColor(40000), band('40k'));
  assert.equal(altitudeColor(-50), band('0'));
  assert.equal(altitudeColor(0), GROUND_COLOR);
  assert.equal(altitudeColor(undefined, true), GROUND_COLOR);
  assert.equal(altitudeColor(undefined), UNKNOWN_COLOR);
  assert.equal(altitudeColor(null), UNKNOWN_COLOR);
});

test('red is used for emergencies only', () => {
  assert.equal(aircraftColor({ emergency: 'general', altitude: 1000 }), EMERGENCY_COLOR);
  const others = [GROUND_COLOR, UNKNOWN_COLOR, ...BANDS.map((b) => b.color)];
  assert.equal(others.includes(EMERGENCY_COLOR), false);
});

test('trail segments join runs of one colour', () => {
  const p = (lat, alt) => ({ lat, lon: 0, alt });
  assert.deepEqual(trailSegments([]), []);
  assert.deepEqual(trailSegments([p(1, 100)]), []);
  assert.deepEqual(trailSegments([p(1, 100), p(2, 100), p(3, 200), p(4, 3000)]), [
    { color: band('0'), latlngs: [[1, 0], [2, 0], [3, 0]] },
    { color: band('2k'), latlngs: [[3, 0], [4, 0]] },
  ]);
});

test('sheet stops are ordered and fit the space', () => {
  for (const available of [0, 100, 300, 568, 844]) {
    for (const safeBottom of [0, 34]) {
      const { peek, half, full } = stopHeights(available, safeBottom);
      assert.ok(peek >= 0 && peek <= half && half <= full && full <= available, `${available}`);
    }
  }
  assert.equal(stopHeights(700, 34).peek - stopHeights(700, 0).peek, 34);
});

test('tapping cycles through the stops', () => {
  assert.deepEqual(STOPS.map(nextStop), ['half', 'full', 'peek']);
});

test('a drag settles on the nearest stop, a flick on the next one', () => {
  const heights = stopHeights(700);
  for (const stop of STOPS) assert.equal(settleStop(heights[stop] + 3, 0, heights), stop);
  assert.equal(settleStop(heights.peek + 10, 1, heights), 'half');
  assert.equal(settleStop(heights.half + 10, 1, heights), 'full');
  assert.equal(settleStop(heights.full - 10, -1, heights), 'half');
  assert.equal(settleStop(heights.half - 10, -1, heights), 'peek');
  assert.equal(settleStop(heights.full, 1, heights), 'full');
  assert.equal(settleStop(heights.peek, -1, heights), 'peek');
});
