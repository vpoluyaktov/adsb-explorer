import assert from 'node:assert/strict';
import { test } from 'node:test';
import { AREA_STYLES } from '../src/radar/draw.js';
import { KIND_LAYERS, LAYERS } from '../src/radar/features.js';
import {
  AREAS, EMERGENCIES, LAYER_TEXT, PARTS, SAMPLE, SAMPLE_TYPE, SYMBOLS, TAG_FORMS,
} from '../src/radar/legend.js';
import {
  EMERGENCY_CODES, emergencyCode, tagLines, targetSymbol,
} from '../src/radar/tags.js';

// The words of a data block, with names, type and digits reduced to their form.
const words = (item, options) => tagLines(item, options).flatMap((line) => line.split(' '))
  .map((word) => {
    if (word === item.flight || word === item.hex) return 'NAME';
    if (word === SAMPLE_TYPE) return 'TYPE';
    return word.replace(/\d/g, '9');
  });

const product = (choices) => Object.entries(choices).reduce((items, [key, values]) => (
  items.flatMap((item) => values.map((value) => ({ ...item, [key]: value })))), [{ hex: 'a00000' }]);

const items = product({
  flight: [undefined, 'SWA1234'],
  altitude: [undefined, -200, 0, 11200],
  speed: [undefined, 0, 250],
  on_ground: [false, true],
  squawk: [undefined, '1200', '4521'],
  emergency: [undefined, ...Object.keys(EMERGENCY_CODES), 'something new'],
});

test('every word a data block can hold is explained', () => {
  const explained = new Set([
    ...words(SAMPLE, { type: SAMPLE_TYPE, phase: 0 }),
    // Said in words with the speed.
    'TYPE',
    ...TAG_FORMS.flatMap(({ item, near }) => words(item, { near })),
    ...EMERGENCIES.flatMap((entry) => words({ ...SAMPLE, ...entry })),
  ]);
  for (const item of items) {
    for (const selected of [false, true]) {
      for (const phase of [0, 1]) {
        for (const near of [false, true]) {
          for (const word of words(item, {
            selected, phase, near, type: SAMPLE_TYPE,
          })) {
            assert.ok(explained.has(word), `"${word}" of ${JSON.stringify(item)}`);
          }
        }
      }
    }
  }
  assert.ok(PARTS.some(([, text]) => text.includes(SAMPLE_TYPE)));
});

test('every symbol and emergency code is explained', () => {
  const drawn = new Set(items.flatMap((item) => [false, true].map((s) => targetSymbol(item, s))));
  assert.deepEqual([...drawn].sort(), SYMBOLS.map((entry) => entry.symbol).sort());
  const codes = new Set(items.map(emergencyCode).filter(Boolean));
  for (const code of codes) assert.ok(EMERGENCIES.some((entry) => entry.text.startsWith(`${code}:`)), code);
});

test('every kind of area and every layer is explained', () => {
  const kinds = AREAS.flatMap((area) => area.kinds).sort();
  assert.deepEqual(kinds, Object.keys(AREA_STYLES).sort());
  assert.deepEqual(kinds, Object.keys(KIND_LAYERS).sort());
  // One sample stands for several kinds only if they are drawn alike.
  for (const { kinds: [first, ...rest] } of AREAS) {
    for (const kind of rest) assert.deepEqual(AREA_STYLES[kind], AREA_STYLES[first], kind);
  }
  assert.deepEqual(Object.keys(LAYER_TEXT).sort(), LAYERS.map(([key]) => key).sort());
});
