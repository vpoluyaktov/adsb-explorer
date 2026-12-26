import assert from 'node:assert/strict';
import { test } from 'node:test';
import { smoothPath } from '../src/smooth.js';
import { colorOf, EMERGENCY_COLOR, ONLINE_COLOR } from '../src/colors.js';
import { defaultSort, nextSelection, sortAircraft } from '../src/lib.js';
import {
  attachedTrail, extendOnlineTrails, mergeOnlineTrails, onlineNote, onlineQuota, received, refreshSeconds,
  smoothed, splitOnline, thinPath, stillFresh, withTrails,
} from '../src/online.js';
import { mergeTrails } from '../src/lib.js';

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

const answer = (time, items) => received(items, 0, time);
const stored = (store, hex = 'a') => store.get(hex).map((p) => [p.t, p.lat]);

test('online trails get a point for each new position, and keep three minutes', () => {
  const store = new Map();
  extendOnlineTrails(store, answer(1000, [at('a', 10, { seen_pos: 2, track: 90, altitude: 500 })]), 1000);
  extendOnlineTrails(store, answer(1010, [at('a', 10, { seen_pos: 12 })]), 1010);
  extendOnlineTrails(store, answer(1020, [at('a', 10.1, { seen_pos: 1 })]), 1020);
  assert.deepEqual(store.get('a')[0], {
    t: 998, lat: 10, lon: 20, alt: 500, track: 90,
  });
  assert.deepEqual(stored(store), [[998, 10], [1019, 10.1]]);
  extendOnlineTrails(store, [], 1199);
  assert.deepEqual(stored(store), [[1019, 10.1]]);
});

test('a late trails answer neither repeats nor goes back', () => {
  const store = new Map();
  extendOnlineTrails(store, answer(1010, [at('a', 10.1)]), 1010);
  extendOnlineTrails(store, answer(1020, [at('a', 10.2)]), 1020);
  const loaded = { a: [{ t: 990, lat: 9.9, lon: 20 }, { t: 1000, lat: 10, lon: 20 }, { t: 1010, lat: 10.1, lon: 20 }], b: [{ t: 1000, lat: 1, lon: 2 }] };
  const merged = mergeOnlineTrails(loaded, store, 1020);
  assert.deepEqual(stored(merged), [[990, 9.9], [1000, 10], [1010, 10.1], [1020, 10.2]]);
  assert.ok(merged.has('b'));
  assert.deepEqual(stored(mergeOnlineTrails(undefined, store, 1020)), [[1010, 10.1], [1020, 10.2]]);
});

test('a trail ends where the aircraft is drawn', () => {
  const points = [{ t: 990, lat: 9.9, lon: 20 }, { t: 1000, lat: 10, lon: 20 }, { t: 1010, lat: 10.1, lon: 20 }];
  // The server's trails can be ahead of the list.
  const behind = answer(1000, [at('a', 10)])[0];
  assert.deepEqual(attachedTrail(points, behind).map((p) => p.t), [990, 1000]);
  const ahead = answer(1020, [at('a', 10.2, { altitude: 900, track: 0 })])[0];
  assert.deepEqual(attachedTrail(points, ahead).at(-1), {
    t: 1020, lat: 10.2, lon: 20, alt: 900, track: 0,
  });
  assert.deepEqual(attachedTrail(undefined, ahead), []);
});

test('an unchanged trail is not worked out again', () => {
  const store = new Map([['a', [{ t: 990, lat: 9.9, lon: 20 }, { t: 1000, lat: 10, lon: 20 }]]]);
  const [first] = withTrails(answer(1000, [at('a', 10)]), store);
  const [again] = withTrails([first], store);
  assert.equal(again.trail, first.trail);
  assert.equal(smoothed(again.trail), smoothed(first.trail));
  assert.ok(smoothed(first.trail).length > 2 || first.trail.length === 2);
  assert.deepEqual(withTrails(answer(1000, [at('z')]), store)[0].trail, []);
});

test('a thin trail keeps what was received and the bends', () => {
  const at = (lat, lon, estimated) => ({ lat, lon, ...(estimated ? { estimated } : {}) });
  const straight = [at(0, 0), at(1, 0, true), at(2, 0, true), at(3, 0)];
  assert.deepEqual(thinPath(straight), [straight[0], straight[3]]);
  const bent = [at(0, 0), at(1, 0, true), at(2, 0, true), at(2, 1, true), at(2, 2)];
  assert.deepEqual(thinPath(bent), [bent[0], bent[2], bent[4]]);
  assert.deepEqual(thinPath(straight.slice(0, 2)), straight.slice(0, 2));
});

test('a remembered curve is the one that would be worked out', () => {
  const points = Array.from({ length: 12 }, (_, i) => ({
    t: i * 10, lat: 10 + 0.05 * Math.sin(i / 4), lon: 20 + 0.05 * Math.cos(i / 4),
  }));
  for (let n = 3; n <= points.length; n += 1) {
    const grown = smoothPath(points.slice(0, n));
    const fresh = smoothPath(points.slice(0, n).map((p) => ({ ...p })));
    assert.equal(grown.length, fresh.length, String(n));
    grown.forEach((p, i) => assert.ok(Math.abs(p.lat - fresh[i].lat) < 1e-4
      && Math.abs(p.lon - fresh[i].lon) < 1e-4, `${n}:${i}`));
  }
});

test('the calls left are told with the time of the next block, where the answer has them', () => {
  const quota = { limit: 500, left: 412, resets: new Date(2026, 0, 1, 16, 0).toISOString() };
  const text = (body) => onlineQuota(body, 'en-US').replace(/\u00a0/g, ' ');
  assert.equal(text({ state: 'ok', quota }), '412 of 500 calls left until 4:00 PM');
  assert.equal(text({ state: 'ok', quota: { ...quota, left: 0 } }),
    '0 of 500 calls left until 4:00 PM');
  assert.equal(text({ state: 'ok', quota: { limit: 500, left: 412 } }), '412 of 500 calls left');
  assert.equal(text({ state: 'off', quota }), '');
  assert.equal(text({ state: 'ok' }), '');
  assert.equal(text({ state: 'ok', quota: { left: 412 } }), '');
  assert.equal(onlineQuota(), '');
});

test('online trails keep 3 minutes, also when nothing new comes; own ones keep 10', () => {
  const store = new Map();
  extendOnlineTrails(store, received([at('a', 10)], 0, 1000), 1000);
  extendOnlineTrails(store, received([at('a', 10.1)], 0, 1100), 1100);
  extendOnlineTrails(store, received([at('a', 10.1)], 0, 1180), 1180);
  assert.deepEqual(store.get('a').map((point) => point.t), [1000, 1100]);
  extendOnlineTrails(store, [], 1181);
  assert.deepEqual(store.get('a').map((point) => point.t), [1100]);
  extendOnlineTrails(store, [], 1281);
  assert.equal(store.size, 0);
  const loaded = { a: [{ t: 800, lat: 1, lon: 2 }, { t: 900, lat: 1.1, lon: 2 }] };
  assert.deepEqual(mergeOnlineTrails(loaded, new Map(), 1000).get('a').map((p) => p.t), [900]);
  assert.equal(mergeTrails(loaded, new Map(), 1000).get('a').length, 2);
});
