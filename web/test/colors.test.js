// All addresses and coordinates are synthetic.
import assert from 'node:assert/strict';
import { test } from 'node:test';

import {
  EMERGENCY_COLOR, PALETTE, assignColors, colorOf, hashHex,
} from '../src/colors.js';
import { gridColors } from '../src/grid.js';

const hexes = (n, prefix = 'a') => Array.from({ length: n }, (_, i) => `${prefix}${String(i).padStart(5, '0')}`);
const preferred = (hex) => PALETTE[hashHex(hex) % PALETTE.length];
// Another address whose preferred color is the same.
const clash = (hex) => hexes(500, 'c').find((other) => preferred(other) === preferred(hex));

test('a lone aircraft gets the color of its hash, every time', () => {
  for (const hex of hexes(30)) {
    const color = assignColors(new Map(), [hex], []).get(hex);
    assert.equal(color, preferred(hex));
    assert.equal(colorOf(undefined, { hex }), color);
  }
});

test('present aircraft do not share a color until the palette is used up', () => {
  const full = assignColors(new Map(), hexes(PALETTE.length), []);
  assert.equal(new Set(full.values()).size, PALETTE.length);
  const more = assignColors(full, hexes(PALETTE.length + 5), []);
  assert.equal(more.size, PALETTE.length + 5);
  for (const color of more.values()) assert.ok(PALETTE.includes(color));
  for (const [hex, color] of full) assert.equal(more.get(hex), color, hex);
});

test('the order of the snapshot does not matter', () => {
  const list = hexes(8);
  assert.deepEqual(assignColors(new Map(), list, []), assignColors(new Map(), [...list].reverse(), []));
});

test('a color is kept while trail data exists, also when lost and returned', () => {
  const first = 'a00000';
  const second = clash(first);
  const both = assignColors(new Map(), [first, second], []);
  assert.notEqual(both.get(first), both.get(second));
  const lost = assignColors(both, [first], [first, second]);
  assert.equal(lost.get(second), both.get(second));
  // Alone again it would get its preferred color, but it keeps the earlier one.
  const back = assignColors(assignColors(lost, [], [first, second]), [second], [second]);
  assert.equal(back.get(second), both.get(second));
  assert.equal(assignColors(both, [first], [first]).has(second), false);
});

test('a returning aircraft does not end up sharing a color with a newcomer', () => {
  const lost = 'a00000';
  const newcomer = clash(lost);
  let colors = assignColors(new Map(), [lost], [lost]);
  colors = assignColors(colors, [newcomer], [lost, newcomer]);
  colors = assignColors(colors, [newcomer, lost], [lost, newcomer]);
  assert.notEqual(colors.get(lost), colors.get(newcomer));
});

test('an emergency is red for as long as it lasts, then the own color returns', () => {
  const colors = assignColors(new Map(), ['a00000'], []);
  const own = colors.get('a00000');
  assert.equal(colorOf(colors, { hex: 'a00000', emergency: 'general' }), EMERGENCY_COLOR);
  assert.equal(colorOf(colors, { hex: 'a00000' }), own);
  assert.equal(PALETTE.includes(EMERGENCY_COLOR), false);
});

const rgb = (color) => [1, 3, 5].map((i) => parseInt(color.slice(i, i + 2), 16) / 255);
function luminance(color) {
  const [r, g, b] = rgb(color).map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}
const contrast = (a, b) => {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
};
function hsl(color) {
  const [r, g, b] = rgb(color);
  const max = Math.max(r, g, b);
  const min = Math.min(r, g, b);
  const d = max - min;
  let h = 0;
  if (d) {
    if (max === r) h = ((g - b) / d + 6) % 6;
    else if (max === g) h = (b - r) / d + 2;
    else h = (r - g) / d + 4;
  }
  const l = (max + min) / 2;
  return { h: h * 60, s: d ? d / (1 - Math.abs(2 * l - 1)) : 0, l };
}

test('every color stands out from the light grounds', () => {
  const grounds = ['#f2efe9' /* OSM land */, gridColors(false).background];
  for (const color of PALETTE) {
    for (const ground of grounds) {
      assert.ok(contrast(color, ground) >= 3, `${color} on ${ground}: ${contrast(color, ground).toFixed(2)}`);
    }
  }
});

// Some colors are too dark for the dark ground; the white outline and casing carry them.
test('the white outline stands out from the dark ground and from every color', () => {
  assert.ok(contrast('#ffffff', gridColors(true).background) >= 3);
  for (const color of PALETTE) assert.ok(contrast('#ffffff', color) >= 3, color);
});

test('no yellows, grays or anything near the emergency red', () => {
  assert.ok(PALETTE.length >= 10);
  assert.equal(new Set(PALETTE).size, PALETTE.length);
  const red = hsl(EMERGENCY_COLOR).h;
  for (const color of PALETTE) {
    const { h, s, l } = hsl(color);
    // Dark oranges read as brown; bright ones in this range would be amber or yellow.
    assert.ok(h < 35 || h > 75 || l < 0.25, `${color} is yellow: hue ${h.toFixed(0)}`);
    assert.ok(h < 75 || h > 90, `${color} is yellow-green: hue ${h.toFixed(0)}`);
    assert.ok(h < 75 || h > 160 || l < 0.5, `${color} is a pale green`);
    assert.ok(s >= 0.3, `${color} is gray`);
    assert.ok(Math.min(Math.abs(h - red), 360 - Math.abs(h - red)) >= 30, `${color} is near red`);
  }
});

test('an aircraft keeps its color when it changes between own and online', () => {
  const online = assignColors(new Map(), [], [], ['a00000', 'b00000']);
  const heard = assignColors(online, ['a00000'], ['a00000'], ['a00000', 'b00000']);
  assert.equal(heard, online);
  // Lost again: the own trail stays, and the online service still has it.
  const lost = assignColors(heard, [], ['a00000'], ['a00000', 'b00000']);
  assert.equal(lost.get('a00000'), online.get('a00000'));
  assert.equal(colorOf(lost, { hex: 'a00000', online: true }), online.get('a00000'));
});

test('own aircraft are kept apart first, and online ones take the least used color', () => {
  const own = hexes(PALETTE.length - 1);
  const crowd = Array.from({ length: PALETTE.length * 3 + 1 }, (_, i) => `b${String(i).padStart(5, '0')}`);
  const colors = assignColors(new Map(), own, [], crowd);
  assert.equal(new Set(own.map((hex) => colors.get(hex))).size, own.length);
  const uses = PALETTE.map((color) => [...colors.values()].filter((c) => c === color).length);
  assert.ok(Math.max(...uses) - Math.min(...uses) <= 1, uses.join());
  // An own newcomer still avoids the other own ones, whatever the online ones use.
  const more = assignColors(colors, [...own, 'c00000'], [], crowd);
  assert.equal(new Set([...own, 'c00000'].map((hex) => more.get(hex))).size, PALETTE.length);
});

test('unchanged colors are the same Map', () => {
  const colors = assignColors(new Map(), ['a00000'], [], ['b00000']);
  assert.equal(assignColors(colors, ['a00000'], ['a00000'], ['b00000']), colors);
  assert.notEqual(assignColors(colors, ['a00000'], [], []), colors);
});
