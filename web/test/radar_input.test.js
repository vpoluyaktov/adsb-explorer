import assert from 'node:assert/strict';
import { test } from 'node:test';
import { keyFactor, PAN_KEYS, wheelFactor } from '../src/radar/input.js';

test('the plus and minus keys zoom, others do not', () => {
  for (const key of ['+', '=']) assert.equal(keyFactor(key), 1.5);
  for (const key of ['-', '_']) assert.equal(keyFactor(key), 1 / 1.5);
  for (const key of ['a', 'Enter', 'ArrowUp']) assert.equal(keyFactor(key), undefined);
  assert.equal(Object.keys(PAN_KEYS).length, 4);
});

test('a wheel zooms in when turned up, faster for a trackpad pinch and in lines', () => {
  assert.equal(wheelFactor({ deltaY: 0 }), 1);
  assert.ok(wheelFactor({ deltaY: -100 }) > 1);
  assert.ok(wheelFactor({ deltaY: 100 }) < 1);
  assert.ok(wheelFactor({ deltaY: -5, ctrlKey: true }) > wheelFactor({ deltaY: -5 }));
  assert.equal(wheelFactor({ deltaY: -3, deltaMode: 1 }), wheelFactor({ deltaY: -48 }));
});
