import assert from 'node:assert/strict';
import test from 'node:test';
import {
  forgetView, loadView, parseView, saveView,
} from '../src/prefs.js';

const VIEWS = {
  '2d': { lat: 10.5, lon: -20.25, zoom: 9.75 },
  '3d': {
    lat: 10.5, lon: 20.5, zoom: 8.3, pitch: 45, bearing: -120, shift: 96,
  },
  radar: { e: -12.5, n: 3, range: 25 },
};

test('a saved view is read back as it was', () => {
  for (const [name, view] of Object.entries(VIEWS)) {
    assert.deepEqual(parseView(name, JSON.stringify(view)), view);
  }
});

test('only the known fields are taken', () => {
  assert.deepEqual(parseView('radar', JSON.stringify({ ...VIEWS.radar, extra: 1 })), VIEWS.radar);
});

test('a missing or damaged value is ignored', () => {
  for (const text of [null, '', 'x', '{', 'null', '5', '[]', '{}', '"2d"']) {
    for (const name of Object.keys(VIEWS)) assert.equal(parseView(name, text), undefined, text);
  }
});

test('every field has to be a number in its range', () => {
  const bad = {
    '2d': { lat: 89, lon: 181, zoom: 20 },
    '3d': {
      lat: -89, lon: -181, zoom: -1, pitch: 80, bearing: 200, shift: 9000,
    },
    radar: { e: 1001, n: -1001, range: 4 },
  };
  for (const [name, values] of Object.entries(bad)) {
    for (const [field, value] of Object.entries(values)) {
      for (const wrong of [value, '1', null, undefined, true]) {
        const text = JSON.stringify({ ...VIEWS[name], [field]: wrong });
        assert.equal(parseView(name, text), undefined, `${name} ${field} ${wrong}`);
      }
    }
  }
});

test('saving, forgetting and each map having its own', () => {
  const items = new Map();
  globalThis.window = {
    localStorage: {
      getItem: (key) => items.get(key) ?? null,
      setItem: (key, value) => items.set(key, value),
      removeItem: (key) => items.delete(key),
    },
  };
  saveView('2d', VIEWS['2d']);
  saveView('radar', VIEWS.radar);
  forgetView('2d');
  assert.equal(loadView('2d'), undefined);
  assert.deepEqual(loadView('radar'), VIEWS.radar);
  delete globalThis.window;
});
