import assert from 'node:assert/strict';
import { test } from 'node:test';

import { compass, historyDots, passesFilter } from '../src/radar/features.js';
import { crosses, LEADER_GAP, placeBlocks, SYMBOL_HALF } from '../src/radar/placement.js';
import { panBy, viewAround } from '../src/radar/projection.js';
import {
  altitudeField, emergencyCode, speedField, tagLines, targetSymbol,
} from '../src/radar/tags.js';

test('altitude and speed round to the nearest, without a negative zero', () => {
  assert.deepEqual([-150, -51, -50, -25, 0, 49, 50, 99949, 99950].map((altitude) => altitudeField({ altitude })),
    ['-01', '-01', '000', '000', '000', '000', '001', '999', '1000']);
  assert.equal(altitudeField({ altitude: null }), 'XXX');
  assert.equal(altitudeField({ on_ground: true }), 'GND');
  assert.deepEqual([0, 4, 5, 995].map((speed) => speedField({ speed })), ['00', '00', '01', '100']);
});

test('an emergency is shown even on a VFR squawk, and without a callsign', () => {
  const item = { hex: 'abc123', squawk: '1200', emergency: 'hijack' };
  assert.deepEqual(tagLines(item), ['abc123 HJ', 'XXX XX']);
  assert.equal(emergencyCode({ emergency: '' }), '');
  assert.equal(targetSymbol(item, true), 'square');
});

test('the compass stays within one turn for any variation', () => {
  for (const variation of [-180, -15.2, -0, 0, 4.9, 180, 359]) {
    const { ticks, reference } = compass(variation);
    assert.equal(reference, 'MAG');
    assert.ok(ticks.every((t) => t.angle >= 0 && t.angle < 360), `${variation}`);
  }
  assert.equal(compass(null).reference, 'TRUE');
});

test('a filter with one bound, and ground at zero', () => {
  const item = { hex: 'a', on_ground: true, altitude: 5000 };
  assert.equal(passesFilter(item, { low: 0, high: null }), true);
  assert.equal(passesFilter(item, { low: 1, high: null }), false);
  assert.equal(passesFilter({ hex: 'a', altitude: -100 }, { low: null, high: 0 }), true);
});

test('history dots skip a gap without inventing points', () => {
  assert.deepEqual(historyDots([{ t: 0 }, { t: 1 }, { t: 100 }]).map((p) => p.t), [1]);
});

// The same targets again must give the same places, whatever the crowding.
test('placement does not oscillate', () => {
  let seed = 7;
  const rnd = () => (seed = (seed * 48271) % 2147483647) / 2147483647;
  const bounds = {
    left: 0, top: 0, right: 390, bottom: 500,
  };
  for (let round = 0; round < 500; round += 1) {
    const targets = Array.from({ length: 1 + Math.floor(rnd() * 25) }, (_, i) => ({
      hex: `h${i}`, x: rnd() * 390, y: rnd() * 500, width: 60, height: 28, forced: rnd() < 0.1,
    }));
    const first = placeBlocks(targets, bounds, new Map(), 22);
    const second = placeBlocks(targets, bounds, first.places, 22);
    const third = placeBlocks([...targets].reverse(), bounds, second.places, 22);
    assert.deepEqual(third.places, second.places, `round ${round}`);
    for (const { hex, forced } of targets) if (forced) assert.ok(third.blocks.has(hex));
  }
});

// A past track can lie beyond the 150 nm of the map; touching it must not move the view.
test('a framed track far out does not jump when panned by nothing', () => {
  const view = viewAround([[180, 0], [220, 10]]);
  const rect = {
    left: 0, top: 0, right: 400, bottom: 600,
  };
  assert.deepEqual(panBy(view, rect, 0, 0), view);
});

test('an unforced block covers nothing and its leader crosses nothing', () => {
  let seed = 11;
  const rnd = () => (seed = (seed * 48271) % 2147483647) / 2147483647;
  const bounds = {
    left: 0, top: 0, right: 390, bottom: 500,
    obstacles: [{ x: 0, y: 440, width: 390, height: 60 }],
  };
  const apart = (a, b) => a.x + a.width <= b.x || b.x + b.width <= a.x
    || a.y + a.height <= b.y || b.y + b.height <= a.y;
  const symbol = (t) => ({
    x: t.x - SYMBOL_HALF, y: t.y - SYMBOL_HALF, width: 2 * SYMBOL_HALF, height: 2 * SYMBOL_HALF,
  });
  let previous = new Map();
  let targets = Array.from({ length: 25 }, (_, i) => ({
    hex: `h${i}`, x: rnd() * 390, y: rnd() * 430, width: 60, height: 28, forced: i < 2,
  }));
  for (let step = 0; step < 300; step += 1) {
    targets = targets.map((t) => ({ ...t, x: t.x + rnd() * 6 - 3, y: t.y + rnd() * 6 - 3 }));
    const { blocks, places } = placeBlocks(targets, bounds, previous, 22);
    previous = places;
    for (const t of targets.filter((u) => !u.forced && blocks.has(u.hex))) {
      const { box, end } = blocks.get(t.hex);
      assert.ok(places.get(t.hex).length <= 2);
      assert.ok(box.x >= 0 && box.y >= 0 && box.x + box.width <= 390 && box.y + box.height <= 500);
      const length = Math.hypot(end.x - t.x, end.y - t.y);
      const start = {
        x: t.x + ((end.x - t.x) * LEADER_GAP) / length, y: t.y + ((end.y - t.y) * LEADER_GAP) / length,
      };
      assert.ok(bounds.obstacles.every((o) => apart(box, o)), `step ${step}: ${t.hex} covers a control`);
      for (const other of targets.filter((u) => u.hex !== t.hex)) {
        assert.ok(apart(box, symbol(other)), `step ${step}: ${t.hex} covers ${other.hex}`);
        assert.ok(!crosses(start, end, symbol(other)), `step ${step}: leader of ${t.hex} over ${other.hex}`);
        const block = blocks.get(other.hex);
        if (!block) continue;
        assert.ok(apart(box, block.box), `step ${step}: ${t.hex} covers the block of ${other.hex}`);
        assert.ok(!crosses(start, end, block.box), `step ${step}: leader of ${t.hex} over a block`);
      }
    }
  }
});
