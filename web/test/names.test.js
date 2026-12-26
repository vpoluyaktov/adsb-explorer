import assert from 'node:assert/strict';
import { test } from 'node:test';
import { computed } from 'vue';
import { labelText } from '../src/labels.js';
import { label, sortAircraft } from '../src/lib.js';
import { tagLines } from '../src/radar/tags.js';
import { knownRegistrations } from '../src/types.js';

test('the name is the callsign, else a known registration, else the hex', () => {
  assert.equal(label({ hex: 'c00001', flight: 'TEST1', registration: 'C-QQQQ' }), 'TEST1');
  assert.equal(label({ hex: 'c00001', flight: '', registration: 'C-QQQQ' }), 'C-QQQQ');
  assert.equal(label({ hex: 'c00001' }), 'c00001');
});

test('a looked up registration renames at once, also in the sorting', () => {
  const list = [{ hex: 'c00002' }, { hex: 'c00003', flight: 'M1' }];
  const order = computed(() => sortAircraft(list, { key: 'callsign', direction: 1 }).map(label));
  assert.deepEqual(order.value, ['M1', 'c00002']);
  knownRegistrations.set('c00002', 'C-ABCD');
  assert.deepEqual(order.value, ['C-ABCD', 'M1']);
  assert.match(labelText(list[0]), /^C-ABCD · /);
  knownRegistrations.delete('c00002');
});

test('the radar tag writes the registration without its dash', () => {
  const item = {
    hex: 'c00004', registration: 'C-QQQQ', altitude: 11200, speed: 250, squawk: '4521',
  };
  assert.equal(tagLines(item)[0], 'CQQQQ');
  assert.equal(tagLines({ ...item, squawk: '1200' }).length, 1);
  assert.equal(tagLines({ ...item, squawk: '1200' }, { selected: true })[0], 'CQQQQ');
  assert.equal(tagLines({ ...item, registration: undefined })[0], 'c00004');
});
