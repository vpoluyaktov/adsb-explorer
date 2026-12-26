// The rule of ARCHITECTURE.md "Proximity", checked against geometry worked out here.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createRenderer, h, shallowRef } from 'vue';

import { useProximity } from '../src/composables/useProximity.js';
import { closePairs } from '../src/proximity.js';

const RADIUS_NM = 3440.065;
const rad = (d) => (d * Math.PI) / 180;

// Great circle distance, and the point reached after some miles on a heading.
function miles(a, b) {
  const s = Math.sin(rad(b.lat - a.lat) / 2) ** 2
    + Math.cos(rad(a.lat)) * Math.cos(rad(b.lat)) * Math.sin(rad(b.lon - a.lon) / 2) ** 2;
  return 2 * RADIUS_NM * Math.asin(Math.sqrt(s));
}
function moved({ lat, lon }, heading, distance) {
  const d = distance / RADIUS_NM;
  const la = Math.asin(Math.sin(rad(lat)) * Math.cos(d) + Math.cos(rad(lat)) * Math.sin(d) * Math.cos(rad(heading)));
  const lo = rad(lon) + Math.atan2(Math.sin(rad(heading)) * Math.sin(d) * Math.cos(rad(lat)),
    Math.cos(d) - Math.sin(rad(lat)) * Math.sin(la));
  return { lat: (la * 180) / Math.PI, lon: (((lo * 180) / Math.PI + 540) % 360) - 180 };
}

let seed = 7;
const random = () => { seed = (seed * 48271) % 2147483647; return seed / 2147483647; };

function sky(count, center = { lat: 10, lon: 20 }, span = 1) {
  return Array.from({ length: count }, (_, i) => {
    const item = {
      hex: `a${String(i).padStart(5, '0')}`,
      lat: center.lat + (random() - 0.5) * span,
      lon: ((center.lon + (random() - 0.5) * span + 540) % 360) - 180,
      altitude: 4000 + Math.floor(random() * 3000),
      speed: 100 + random() * 400,
      track: random() * 360,
      seen_pos: random() * 18,
    };
    if (random() < 0.1) item.on_ground = true;
    if (random() < 0.1) delete item.altitude;
    if (random() < 0.1) delete item.speed;
    return item;
  });
}

const now = (item) => (item.speed === undefined || item.track === undefined
  ? item : moved(item, item.track, (item.speed * (item.seen_pos ?? 0)) / 3600));

function expected(aircraft, { nm, feet }) {
  const flying = aircraft.filter((a) => !a.on_ground && a.altitude !== undefined && a.seen_pos <= 15);
  const out = [];
  flying.forEach((a, i) => flying.slice(i + 1).forEach((b) => {
    const d = miles(now(a), now(b));
    const up = Math.abs(a.altitude - b.altitude);
    // Skip what lies so near the limit that the two models of the earth may differ.
    if (Math.abs(d - nm) > 0.01) out.push({ key: `${a.hex}|${b.hex}`, close: d < nm && up < feet });
    else out.push({ key: `${a.hex}|${b.hex}`, close: undefined });
  }));
  return out;
}

for (const [name, center] of [['lat 10', { lat: 10, lon: 20 }], ['date line', { lat: 10, lon: 179.9 }], ['far north', { lat: 75, lon: 20 }]]) {
  test(`random skies agree with every pair compared, ${name}`, () => {
    for (const nm of [0.5, 3, 10]) {
      for (const feet of [500, 2000]) {
        const aircraft = sky(200, center);
        const got = closePairs(aircraft, { on: true, nm, feet });
        const keys = new Set(got.map((p) => p.key));
        for (const { key, close } of expected(aircraft, { nm, feet })) {
          if (close !== undefined) assert.equal(keys.has(key), close, `${key} at ${nm} nm, ${feet} ft`);
        }
        assert.equal(keys.size, got.length, 'no pair twice');
        assert.deepEqual(got.map((p) => p.nm), got.map((p) => p.nm).sort((x, y) => x - y));
      }
    }
  });
}

test('one aircraft listed twice is not a pair', () => {
  const a = { hex: 'abc123', lat: 10, lon: 20, altitude: 5000, seen_pos: 0 };
  assert.deepEqual(closePairs([a, { ...a, lat: 10.001 }], { on: true, nm: 3, feet: 1000 }), []);
});

test('200 aircraft cost no noticeable time, also all in one place', () => {
  for (const span of [1, 0.01]) {
    const aircraft = sky(200, undefined, span);
    let previous = new Set();
    // The fastest round, so that a busy machine does not fail it.
    let each = Infinity;
    for (let i = 0; i < 20; i += 1) {
      const started = performance.now();
      previous = new Set(closePairs(aircraft, { on: true, nm: 10, feet: 2000 }, previous).map((p) => p.key));
      each = Math.min(each, performance.now() - started);
    }
    console.log(`span ${span} degrees: ${previous.size} pairs, ${each.toFixed(1)} ms a snapshot`);
    assert.ok(each < 100, `${each} ms`);
  }
});

const node = () => ({});
const { createApp } = createRenderer({
  createElement: node, createText: node, createComment: node, insert() {}, remove() {},
  setText() {}, setElementText() {}, patchProp() {}, parentNode: () => null, nextSibling: () => null,
});

test('a new setting applies at once: the old pairs get no allowance', async () => {
  const stored = new Map();
  globalThis.window = { localStorage: { getItem: (k) => stored.get(k) ?? null, setItem: (k, v) => stored.set(k, v) } };
  const plane = (hex, lat) => ({ hex, lat, lon: 20, altitude: 5000, seen_pos: 0 });
  // 2.1 nm apart: marked at 3 nm, not at 2 nm.
  const view = shallowRef({
    connection: 'live', decoder: { ok: true }, aircraft: [plane('a', 10), plane('b', 10 + 2.1 / 60.04)],
  });
  let pairs;
  let proximity;
  const app = createApp({
    setup() {
      pairs = useProximity(view, () => false);
      return () => h({
        inject: ['proximity'],
        created() { proximity = this.proximity; },
        render: () => null,
      });
    },
  });
  app.mount({});
  assert.equal(pairs.value.length, 1);
  proximity.set({ nm: 2 });
  assert.equal(JSON.parse(stored.get('adsb.proximity')).nm, 2);
  await null;
  await null;
  assert.equal(pairs.value.length, 0);
  app.unmount();
});
