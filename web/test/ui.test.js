import assert from 'node:assert/strict';
import { test } from 'node:test';

import { STOPS, nextStop, settleStop, stopHeights } from '../src/sheet.js';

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
