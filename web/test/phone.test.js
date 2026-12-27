import assert from 'node:assert/strict';
import { test } from 'node:test';
import {
  CLOSED, nextMenu, SETTINGS_ROWS, VIEWS,
} from '../src/phone.js';
import { MODES } from '../src/prefs.js';

test('each view gets its own rows, Raw none', () => {
  assert.deepEqual(VIEWS.map(([mode]) => mode), MODES);
  assert.deepEqual(Object.keys(SETTINGS_ROWS).sort(), [...MODES].sort());
  assert.deepEqual(SETTINGS_ROWS['2d'], ['replay', 'street', 'proximity']);
  assert.deepEqual(SETTINGS_ROWS['3d'], ['replay', 'street', 'curtain', 'height', 'proximity']);
  assert.deepEqual(SETTINGS_ROWS.radar,
    ['replay', 'range', 'layers', 'filter', 'line', 'proximity', 'legend']);
  assert.deepEqual(SETTINGS_ROWS.raw, []);
});

const toggle = (menu, name) => nextMenu(menu, { type: 'toggle', name });

test('only one of menu and panel is open, and its button closes it', () => {
  const view = toggle(CLOSED, 'view');
  assert.equal(view.open, 'view');
  assert.equal(toggle(view, 'settings').open, 'settings');
  assert.deepEqual(toggle(view, 'view'), CLOSED);
});

test('it closes on a view change, a tap outside and the sheet opening', () => {
  const layers = nextMenu(toggle(CLOSED, 'settings'), { type: 'page', name: 'layers' });
  assert.deepEqual(layers, { open: 'settings', page: 'layers' });
  for (const action of [{ type: 'mode' }, { type: 'close' }, { type: 'sheet', stop: 'half' },
    { type: 'sheet', stop: 'full' }]) {
    assert.deepEqual(nextMenu(layers, action), CLOSED, JSON.stringify(action));
  }
  assert.equal(nextMenu(layers, { type: 'sheet', stop: 'peek' }), layers);
  // Opened again it starts at the rows.
  assert.equal(toggle(nextMenu(layers, { type: 'close' }), 'settings').page, '');
  assert.deepEqual(nextMenu(CLOSED, { type: 'page', name: 'layers' }), CLOSED);
});
