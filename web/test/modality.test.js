import assert from 'node:assert/strict';
import { test } from 'node:test';
import { modalityAfter, watchModality } from '../src/modality.js';

const press = (key, more = {}) => ({ type: 'keydown', key, ...more });
const pointer = { type: 'pointerdown' };

test('a pointer hides the rings, a key brings them back', () => {
  assert.equal(modalityAfter(pointer, undefined), 'pointer');
  assert.equal(modalityAfter(pointer, 'keyboard'), 'pointer');
  for (const key of ['Tab', 'Enter', ' ', 'Escape', 'ArrowUp', '+', '-']) {
    assert.equal(modalityAfter(press(key), 'pointer'), 'keyboard', key);
  }
  assert.equal(modalityAfter(press('Tab', { shiftKey: true }), 'pointer'), 'keyboard');
});

test('shortcuts and modifier keys alone change nothing', () => {
  for (const event of [press('Shift', { shiftKey: true }), press('Meta', { metaKey: true }),
    press('4', { metaKey: true, shiftKey: true }), press('+', { ctrlKey: true }),
    press('Tab', { altKey: true })]) {
    assert.equal(modalityAfter(event, 'pointer'), 'pointer', event.key);
    assert.equal(modalityAfter(event, undefined), undefined, event.key);
  }
});

test('the root element carries it, noted before other listeners', () => {
  const listeners = {};
  const root = { dataset: {} };
  watchModality({
    addEventListener: (type, listener, capture) => {
      assert.equal(capture, true);
      listeners[type] = listener;
    },
  }, root);
  listeners.pointerdown(pointer);
  assert.equal(root.dataset.input, 'pointer');
  listeners.keydown(press('Tab'));
  assert.equal(root.dataset.input, 'keyboard');
});
