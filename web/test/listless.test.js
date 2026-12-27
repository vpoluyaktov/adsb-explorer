import assert from 'node:assert/strict';
import test from 'node:test';
import { ref, watch } from 'vue';
import { nextSelection } from '../src/lib.js';
import { forgetAtReplayEdges, keepOwnChoice } from '../src/selection.js';

test('without the list the page drops its own selection, not the user\'s', () => {
  for (const [automatic, kept] of [[true, undefined], [false, 'abc']]) {
    const listless = ref(false);
    const selected = ref('abc');
    keepOwnChoice(listless, ref(automatic), selected);
    listless.value = true;
    assert.equal(selected.value, kept);
  }
});

test('without the list nothing is selected by itself', () => {
  const list = [{ hex: 'one' }];
  const options = { phone: false, fresh: true, listless: true };
  assert.equal(nextSelection(undefined, list, options), undefined);
  assert.equal(nextSelection('gone', list, options), 'gone');
  assert.equal(nextSelection(undefined, list, { ...options, listless: false }), 'one');
});

test('a replay starts and ends with nothing selected', () => {
  const replayed = ref(false);
  const selected = ref('live');
  // What a details panel would look up: each new selection.
  const looked = [];
  watch(selected, (hex) => { if (hex) looked.push(hex); }, { flush: 'sync' });
  let started = 0;
  forgetAtReplayEdges(() => replayed.value, selected, () => { started += 1; });
  replayed.value = true;
  assert.equal(selected.value, undefined);
  selected.value = 'picked';
  replayed.value = false;
  assert.equal(selected.value, undefined);
  assert.deepEqual(looked, ['picked']);
  assert.equal(started, 1);
});
