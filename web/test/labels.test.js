// All addresses are synthetic. Thinning and hit testing are also covered in
// map3d.test.js and selection.test.js, through the 3D re-export.
import assert from 'node:assert/strict';
import { test } from 'node:test';

import * as math from '../src/map3d/math.js';
import {
  LABEL_MARGIN_PX, labelText, pickLabel, placeLabel, thinLabels,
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
