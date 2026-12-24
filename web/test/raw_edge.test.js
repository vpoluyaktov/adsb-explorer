import assert from 'node:assert/strict';
import { test } from 'node:test';

import {
  addMessages, emptyBuffer, hold, MAX_MESSAGES, newCount, shownMessages, visibleRange,
} from '../src/raw/buffer.js';
import { splitHex } from '../src/raw/format.js';

const batch = (from, to) => Array.from({ length: to - from + 1 }, (_, i) => ({
  n: from + i, t: 1000 + from + i, kind: (from + i) % 2 ? 'position' : 'velocity', icao: 'abc123',
}));
const all = { kind: '' };

test('a long pause keeps the held list and memory bounded', () => {
  let buffer = hold(addMessages(emptyBuffer(), batch(1, 10)), true);
  for (let from = 11; from < 3000; from += 100) buffer = addMessages(buffer, batch(from, from + 99));
  assert.equal(buffer.messages.length, MAX_MESSAGES);
  assert.deepEqual(shownMessages(buffer, all).map((m) => m.n), batch(1, 10).map((m) => m.n).reverse());
  assert.equal(newCount(buffer, all), MAX_MESSAGES);
  assert.equal(newCount(buffer, { kind: 'velocity' }), MAX_MESSAGES / 2);
});

test('the last 200 sent again after hiding the page add nothing twice', () => {
  let buffer = addMessages(emptyBuffer(), batch(1, 500));
  buffer = addMessages(buffer, batch(401, 600));
  assert.deepEqual(buffer.messages.map((m) => m.n), batch(1, 600).map((m) => m.n).reverse());
});

test('rows to draw stay inside the list, also while it bounces', () => {
  for (const count of [0, 1, 5, 1000]) {
    for (const top of [-200, 0, 39, 41, 39999, 1e6]) {
      const { first, last } = visibleRange(count, 40, top, 600);
      assert.ok(first >= 0 && first <= last && last <= count, `${count} ${top}: ${first}-${last}`);
      assert.ok(last - first <= 24, `${last - first} rows`);
    }
  }
});

test('the tinted parts always spell the whole message', () => {
  for (let df = 0; df < 32; df += 1) {
    for (const hex of ['8D4840D6202CC371C32CE0576098', '20000F1F684A6C', 'AB', '']) {
      assert.equal(splitHex(hex, df).map((p) => p.text).join(''), hex, `DF${df} ${hex}`);
    }
  }
});
