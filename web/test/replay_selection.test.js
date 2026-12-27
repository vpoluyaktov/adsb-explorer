import assert from 'node:assert/strict';
import test from 'node:test';
import { ref, watch } from 'vue';
import { replaySelection } from '../src/replay/selection.js';

// Records what a details panel would look up: each new selection that may be.
function page(automaticChoice) {
  const replaying = ref(true);
  const automatic = ref(automaticChoice);
  const selected = ref('replayed');
  const lookUp = replaySelection(replaying, automatic, selected);
  const looked = [];
  watch(() => (lookUp.value ? selected.value : undefined), (hex) => {
    if (hex) looked.push(hex);
  }, { immediate: true, flush: 'sync' });
  return { replaying, selected, looked };
}

test('back to live looks up nothing that nobody picked', () => {
  const { replaying, selected, looked } = page(true);
  assert.deepEqual(looked, []);
  replaying.value = false;
  assert.equal(selected.value, undefined);
  assert.deepEqual(looked, []);
});

test('a picked aircraft stays selected', () => {
  const { replaying, selected, looked } = page(false);
  replaying.value = false;
  assert.equal(selected.value, 'replayed');
  assert.deepEqual(looked, ['replayed']);
});
