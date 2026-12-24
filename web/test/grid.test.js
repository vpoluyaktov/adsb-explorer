// All coordinates are synthetic.
import assert from 'node:assert/strict';
import { test } from 'node:test';

import { GRID_COLORS, gridColors, gridLines } from '../src/grid.js';
import { parseTiles } from '../src/prefs.js';
import { mercator } from '../src/map3d/math.js';

const close = (actual, expected) => assert.ok(
  Math.abs(actual - expected) < 1e-9, `${actual} is not ${expected}`,
);
// Mercator positions of the meridians and parallels of a grid, ascending.
function axes(lines) {
  const meridians = lines.filter(([a, b]) => a[0] === b[0]).map(([a]) => mercator(a[0], 0).x);
  const parallels = lines.filter(([a, b]) => a[1] === b[1]).map(([a]) => mercator(0, a[1]).y);
  return [meridians.sort((a, b) => a - b), parallels.sort((a, b) => a - b)];
}
const spacing = (values) => values.slice(1).map((v, i) => v - values[i]);
const center = { lat: 45, lon: 10 };

test('the street map is shown unless it was switched off', () => {
  assert.equal(parseTiles('off'), false);
  for (const value of ['on', null, undefined, '', 'x']) assert.equal(parseTiles(value), true, String(value));
});

test('light and dark have their own green', () => {
  assert.equal(gridColors(false), GRID_COLORS.light);
  assert.equal(gridColors(true), GRID_COLORS.dark);
  for (const { background, line } of Object.values(GRID_COLORS)) {
    const [r, g, b] = background.match(/[0-9a-f]{2}/gi).map((h) => parseInt(h, 16));
    assert.ok(g > r && g > b, background);
    assert.notEqual(line, background);
  }
});

test('cells are square, 128 to 256 px, and anchored to the world', () => {
  for (const zoom of [3, 7, 7.5, 7.99, 12]) {
    const cell = 2 ** -(Math.floor(zoom) + 2);
    const pixels = cell * 512 * 2 ** zoom;
    assert.ok(pixels >= 128 && pixels < 256, `zoom ${zoom}: ${pixels} px`);
    const [meridians, parallels] = axes(gridLines(center, zoom).lines);
    for (const values of [meridians, parallels]) {
      assert.ok(values.length > 1);
      spacing(values).forEach((step) => close(step, cell));
      values.forEach((v) => close(v / cell, Math.round(v / cell)));
    }
    // The lines reach far beyond any screen on every side of the center.
    const { x, y } = mercator(center.lon, center.lat);
    const reach = 2000 / (512 * 2 ** zoom);
    assert.ok(meridians[0] < x - reach && meridians.at(-1) > x + reach);
    // Near the poles the world ends first.
    assert.ok(parallels[0] <= Math.max(cell, y - reach) && parallels.at(-1) >= Math.min(1 - cell, y + reach));
  }
});

test('the key changes only when the lines do', () => {
  const first = gridLines(center, 8);
  assert.deepEqual(gridLines({ lat: 45.001, lon: 10.001 }, 8.9), first);
  assert.notEqual(gridLines(center, 9).key, first.key);
  assert.notEqual(gridLines({ lat: 45, lon: 30 }, 8).key, first.key);
});

test('the grid stays valid at the edges of the world', () => {
  for (const [at, zoom] of [[{ lat: 0, lon: 0 }, -1], [{ lat: 85, lon: 179.9 }, 0], [{ lat: -85, lon: -180 }, 2]]) {
    const { lines } = gridLines(at, zoom);
    assert.ok(lines.length > 0);
    for (const [lon, lat] of lines.flat()) {
      assert.ok(Number.isFinite(lon) && Math.abs(lat) <= 85.06, `${lon} ${lat}`);
    }
  }
});
