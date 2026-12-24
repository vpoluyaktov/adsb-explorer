// All addresses are synthetic.
import assert from 'node:assert/strict';
import { test } from 'node:test';

import { nextSelection } from '../src/lib.js';
import { pickLabel } from '../src/map3d/math.js';

const list = (...ids) => ids.map((hex) => ({ hex }));
const desktop = { phone: false, fresh: true };
const phone = { phone: true, fresh: true };

test('desktop: the first of the list on first load, nothing without aircraft', () => {
  assert.equal(nextSelection(undefined, list('a', 'b'), desktop), 'a');
  assert.equal(nextSelection(undefined, [], desktop), undefined);
});

test('a present selection survives re-sorting and new first aircraft', () => {
  for (const layout of [desktop, phone]) {
    assert.equal(nextSelection('b', list('a', 'b'), layout), 'b');
    assert.equal(nextSelection('b', list('c', 'a', 'b'), layout), 'b');
  }
});

test('a lost aircraft is replaced by the first one, and does not take it back', () => {
  for (const layout of [desktop, phone]) {
    const next = nextSelection('b', list('a', 'c'), layout);
    assert.equal(next, 'a');
    assert.equal(nextSelection(next, list('b', 'a', 'c'), layout), 'a');
    assert.equal(nextSelection('b', [], layout), undefined);
  }
});

test('a stale or disconnected feed keeps the selection', () => {
  for (const phoneLayout of [false, true]) {
    const stale = { phone: phoneLayout, fresh: false };
    assert.equal(nextSelection('b', [], stale), 'b');
    assert.equal(nextSelection('b', list('a'), stale), 'b');
  }
});

test('the phone list selects nothing by itself', () => {
  for (const fresh of [true, false]) {
    assert.equal(nextSelection(undefined, list('a'), { phone: true, fresh }), undefined);
  }
});

const box = (hex, x, y = 0) => ({ hex, x, y, width: 40, height: 20 });

test('a label is hit inside and within the margin, not beyond', () => {
  const boxes = [box('a', 100, 100)];
  for (const [x, y] of [[100, 100], [120, 110], [140, 120], [92, 100], [148, 128], [120, 92]]) {
    assert.equal(pickLabel(boxes, { x, y }, 8), 'a', `${x},${y}`);
  }
  for (const [x, y] of [[91, 110], [149, 110], [120, 91], [120, 129]]) {
    assert.equal(pickLabel(boxes, { x, y }, 8), undefined, `${x},${y}`);
  }
  assert.equal(pickLabel([], { x: 0, y: 0 }, 8), undefined);
});

test('the topmost of overlapping labels wins', () => {
  assert.equal(pickLabel([box('under', 0), box('over', 20)], { x: 30, y: 10 }, 8), 'over');
});

test('a direct hit wins over the margin of a label above', () => {
  assert.equal(pickLabel([box('hit', 0), box('near', 44)], { x: 38, y: 10 }, 8), 'hit');
});
