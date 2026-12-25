import assert from 'node:assert/strict';
import { test } from 'node:test';
import { colorOf, EMERGENCY_COLOR, ONLINE_COLOR } from '../src/colors.js';
import { defaultSort, nextSelection, sortAircraft } from '../src/lib.js';
import {
  onlineNote, received, refreshSeconds, splitOnline, stillFresh,
} from '../src/online.js';

const at = (hex, lat = 10, more = {}) => ({
  hex, lat, lon: 20, ...more,
});
const hexes = (list) => list.map((item) => item.hex);

test('an answer is marked, and entries without a position or hex are dropped', () => {
  const list = received([at('a'), { hex: 'b' }, { lat: 1, lon: 2 }, null], 5000);
  assert.deepEqual(list, [{
    ...at('a'), online: true, received: 5000, emergency: undefined,
  }]);
  assert.deepEqual(received(undefined, 0), []);
});

test('only the emergency squawks are emergencies', () => {
  const squawks = ['7500', '7600', '7700', '1200'].map((squawk) => at('a', 10, { squawk }));
  assert.deepEqual(received(squawks, 0).map((item) => item.emergency),
    ['hijack', 'radio_failure', 'general', undefined]);
});

test('own reception comes first', () => {
  const own = [at('a'), { hex: 'b' }];
  const { listed, drawn } = splitOnline(own, [at('a', 11), at('b', 11), at('c')]);
  assert.deepEqual(hexes(listed), ['c']);
  // An own aircraft without a position is marked where the online source has it.
  assert.deepEqual(hexes(drawn), ['b', 'c']);
  assert.deepEqual(splitOnline([], []), { listed: [], drawn: [] });
});

test('an aircraft moves between own and online in both directions', () => {
  const online = [at('a'), at('b')];
  assert.deepEqual(hexes(splitOnline([at('a')], online).listed), ['b']);
  assert.deepEqual(hexes(splitOnline([], online).listed), ['a', 'b']);
});

test('the others are sorted like the own ones and never chosen automatically', () => {
  const home = { lat: 10, lon: 20 };
  const { listed } = splitOnline([], [at('far', 12), at('near', 10.1)]);
  assert.deepEqual(hexes(sortAircraft(listed, defaultSort(home), home)), ['near', 'far']);
  assert.equal(nextSelection(undefined, [], { phone: false, fresh: true }), undefined);
});

test('old positions are gone', () => {
  const list = received([at('a', 10, { seen_pos: 50 }), at('b')], 0);
  assert.deepEqual(hexes(stillFresh(list, 10000)), ['a', 'b']);
  assert.deepEqual(hexes(stillFresh(list, 10001)), ['b']);
  assert.deepEqual(stillFresh(list, 60001), []);
});

test('how soon to ask again', () => {
  assert.equal(refreshSeconds(20), 20);
  assert.equal(refreshSeconds(0), 2);
  assert.equal(refreshSeconds(undefined), 10);
  assert.equal(refreshSeconds('5'), 10);
});

test('the line below the switch', () => {
  const resumes = new Date(2026, 0, 1, 16, 0).toISOString();
  assert.equal(onlineNote({ state: 'limit', resumes }, 'en-US').replace(/\u00a0/g, ' '),
    'Paused until 4:00 PM: daily limit reached');
  assert.equal(onlineNote({ state: 'limit' }), 'Paused: daily limit reached');
  assert.equal(onlineNote({ state: 'unavailable' }), 'adsb.lol does not answer');
  assert.equal(onlineNote({ state: 'ok' }), '');
  assert.equal(onlineNote({ state: 'off' }), '');
  assert.equal(onlineNote(), '');
});

test('online aircraft have no color of their own, but an emergency is red', () => {
  assert.equal(colorOf(new Map(), { hex: 'a', online: true }), ONLINE_COLOR);
  assert.equal(colorOf(new Map(), { hex: 'a', online: true, emergency: 'general' }),
    EMERGENCY_COLOR);
});
