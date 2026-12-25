// All addresses are synthetic. Thinning and hit testing are also covered in
// map3d.test.js and selection.test.js, through the 3D re-export.
import assert from 'node:assert/strict';
import { test } from 'node:test';

import * as math from '../src/map3d/math.js';
import {
  fitLabels, fitOwnLabels, LABEL_AWAY_MS, LABEL_MARGIN_PX, labelText, pickLabel, placeLabel, symbolBox, thinLabels,
} from '../src/labels.js';

const size = { width: 80, height: 20 };

test('2D and 3D share the thinning and hit test', () => {
  assert.equal(math.thinLabels, thinLabels);
  assert.equal(math.pickLabel, pickLabel);
  assert.ok(LABEL_MARGIN_PX > 0);
});

test('the text is callsign or hex, and altitude', () => {
  assert.match(labelText({ hex: 'abc123', flight: 'TEST1', altitude: 3000 }), /^TEST1 · .*3.?000/);
  assert.match(labelText({ hex: 'abc123' }), /^abc123 · –$/);
});

test('a label sits to the right of its aircraft, above the anchor', () => {
  assert.deepEqual(placeLabel({ x: 100, y: 200 }, size, 400, 10), { x: 110, y: 180, ...size });
});

test('it flips to the left where the right side has no room', () => {
  // The last position that fits keeps 4 px to the edge.
  assert.equal(placeLabel({ x: 306, y: 50 }, size, 400, 10).x, 316);
  assert.equal(placeLabel({ x: 307, y: 50 }, size, 400, 10).x, 217);
});

test('on a map too narrow for either side it stays inside the left edge', () => {
  assert.equal(placeLabel({ x: 50, y: 50 }, size, 100, 10).x, 4);
});

const item = (hex, x, y, rank = 0) => ({
  hex, anchor: { x, y }, size, clear: 10, rank,
});
const room = { width: 400, height: 400, taken: [] };
const apart = (a, b) => a.x + a.width <= b.x || b.x + b.width <= a.x
  || a.y + a.height <= b.y || b.y + b.height <= a.y;

test('online labels cover nothing and each other not, the nearest first', () => {
  const taken = [{ x: 0, y: 0, width: 400, height: 90 }];
  const items = Array.from({ length: 30 }, (_, i) => item(`a${i}`, 100 + (i % 3) * 5, 200, 30 - i));
  const { boxes } = fitLabels(items, { ...room, taken }, new Map(), 0);
  assert.ok(boxes.has('a29'));
  const all = [...boxes.values()];
  assert.ok(all.length > 0 && all.length < 30);
  all.forEach((a, i) => {
    assert.ok(apart(a, taken[0]));
    all.slice(i + 1).forEach((b) => assert.ok(apart(a, b)));
  });
});

test('a shown online label keeps its side and is not displaced by a nearer newcomer', () => {
  const b = item('b', 200, 200, 5);
  const first = fitLabels([b], room, new Map(), 0);
  const next = fitLabels([item('a', 200, 200, 1), b], room, first.memory, 1000);
  assert.deepEqual(next.boxes.get('b'), first.boxes.get('b'));
});

test('an online label that lost its place returns only after a while', () => {
  const b = item('b', 200, 200);
  const full = { ...room, taken: [{ x: 0, y: 0, width: 400, height: 400 }] };
  let { memory } = fitLabels([b], room, new Map(), 0);
  ({ memory } = fitLabels([b], full, memory, 1000));
  const soon = fitLabels([b], room, memory, 1000 + LABEL_AWAY_MS - 1);
  assert.equal(soon.boxes.size, 0);
  assert.equal(fitLabels([b], room, soon.memory, 1000 + LABEL_AWAY_MS + 1).boxes.size, 1);
});

// Two aircraft about 45 px apart, the other to the lower left of the selected one.
const selectedAt = { x: 200, y: 200 };
const lower = { x: 160, y: 215 };
const own = (hex, anchor) => ({
  hex, anchor, size: { width: 130, height: 20 }, clear: 17,
  home: placeLabel(anchor, { width: 130, height: 20 }, 430, 17),
});
const forced = placeLabel(selectedAt, { width: 130, height: 20 }, 430, 24);
const scope = (taken = [], fixed = [forced]) => ({
  width: 430, height: 600, taken, fixed,
});
const planes = [selectedAt, lower].map((at) => symbolBox(at, 13));

test('an own label that the selected one would hide takes another place', () => {
  const item = own('b', lower);
  assert.ok(!apart(item.home, forced));
  const { boxes } = fitOwnLabels([item], scope(planes), new Map(), 0);
  const box = boxes.get('b');
  assert.ok(apart(box, forced));
  planes.forEach((plane) => assert.ok(apart(box, plane)));
});

test('a moved own label keeps its side when home is free again, while that side is', () => {
  const first = fitOwnLabels([own('b', lower)], scope(planes), new Map(), 0);
  const next = fitOwnLabels([own('b', lower)], scope(planes, []), first.memory, 1000);
  assert.deepEqual(next.boxes.get('b'), first.boxes.get('b'));
  const blocked = fitOwnLabels([own('b', lower)],
    scope([...planes, first.boxes.get('b')], []), next.memory, 2000);
  assert.deepEqual(blocked.boxes.get('b'), own('b', lower).home);
});

test('an own label shown at home stays shown, over a control or a symbol if need be', () => {
  const item = own('b', lower);
  const everywhere = [{ x: 0, y: 0, width: 430, height: 600 }];
  const { boxes } = fitOwnLabels([item], scope(everywhere, []), new Map(), 0);
  assert.deepEqual(boxes.get('b'), item.home);
  // But never over another label.
  assert.equal(fitOwnLabels([item], scope(everywhere), new Map(), 0).boxes.size, 0);
});

test('moving one label aside does not take the home of a later one', () => {
  const items = [own('b', lower), own('c', { x: 40, y: 215 })];
  const { boxes } = fitOwnLabels(items, scope(planes), new Map(), 0);
  if (apart(items[1].home, forced)) assert.deepEqual(boxes.get('c'), items[1].home);
  const all = [...boxes.values()];
  all.forEach((a, i) => all.slice(i + 1).forEach((b) => assert.ok(apart(a, b))));
});
