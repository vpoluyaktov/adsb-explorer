import assert from 'node:assert/strict';
import test from 'node:test';
import { prepareMap } from '../src/radar/airspace.js';
import {
  altitudeLabel, compass, directionOffset, edgePoint, filterText, historyDots, labelPoint, layerOf,
  mapAgeDays, parseBound, parseLayers, parseLine, passesFilter,
} from '../src/radar/features.js';
import { blockAt, crosses, placeBlocks } from '../src/radar/placement.js';
import {
  panBy, projection, RANGE, ringStep, screenOf, viewAround, zoomAt,
} from '../src/radar/projection.js';
import {
  alternatePhase, altitudeField, speedField, tagColumns, tagLines, targetSymbol,
} from '../src/radar/tags.js';

const near = (got, want, by = 0.05) => assert.ok(Math.abs(got - want) <= by, `${got} is not ${want}`);

test('projection keeps distance and direction from the receiver', () => {
  const project = projection({ lat: 10.5, lon: 20.5 });
  assert.deepEqual(project(10.5, 20.5).map(Math.round), [0, 0]);
  const [e, n] = project(11.5, 20.5);
  near(e, 0);
  near(n, 60.04);
  const [east, north] = project(10.5, 21.5);
  near(east, 60.04 * Math.cos((10.5 * Math.PI) / 180), 0.1);
  near(north, 0.1, 0.1);
});

const rect = {
  left: 0, top: 0, right: 400, bottom: 600,
};
const view = { e: 0, n: 0, range: 40 };

test('the range is the radius across the shorter side, north up', () => {
  const screen = screenOf(view, rect);
  assert.deepEqual(screen.at([40, 0]), { x: 400, y: 300 });
  assert.deepEqual(screen.at([0, 40]), { x: 200, y: 100 });
  assert.deepEqual(screen.from({ x: 400, y: 300 }), [40, 0]);
});

test('zoom keeps the point in place and stays within the range limits', () => {
  const point = { x: 300, y: 100 };
  const zoomed = zoomAt(view, rect, point, 2);
  assert.equal(zoomed.range, 20);
  assert.deepEqual(screenOf(zoomed, rect).from(point), screenOf(view, rect).from(point));
  assert.equal(zoomAt(view, rect, point, 100).range, RANGE.min);
  assert.equal(zoomAt(view, rect, point, 0.001).range, RANGE.max);
  assert.deepEqual(panBy(view, rect, 50, -50), { e: -10, n: -10, range: 40 });
});

test('a track is framed; one point gets the smallest range', () => {
  assert.equal(viewAround([]), undefined);
  assert.deepEqual(viewAround([[3, 4]]), { e: 3, n: 4, range: RANGE.min });
  assert.deepEqual(viewAround([[-10, 0], [30, 10]]), { e: 10, n: 5, range: 27 });
  assert.deepEqual([5, 20, 40, 150].map(ringStep), [2, 5, 10, 25]);
});

test('data block fields, with unknowns', () => {
  assert.equal(altitudeField({ altitude: 11200 }), '112');
  assert.equal(altitudeField({ altitude: 940 }), '009');
  assert.equal(altitudeField({ altitude: -200 }), '-02');
  assert.equal(altitudeField({ on_ground: true, altitude: 100 }), 'GND');
  assert.equal(altitudeField({}), 'XXX');
  assert.equal(speedField({ speed: 250 }), '25');
  assert.equal(speedField({ speed: 4 }), '00');
  assert.equal(speedField({}), 'XX');
});

test('the second line alternates with the type when known', () => {
  const item = { hex: 'abc123', altitude: 3000, speed: 210 };
  assert.deepEqual([0, 3999, 4000, 8000].map(alternatePhase), [0, 0, 1, 0]);
  assert.deepEqual(tagLines(item, { type: 'B738', phase: 0 }), ['abc123', '030 21']);
  assert.deepEqual(tagLines(item, { type: 'B738', phase: 1 }), ['abc123', '030 B738']);
  assert.deepEqual(tagLines(item, { phase: 1 }), ['abc123', '030 21']);
  assert.equal(tagColumns(item, { type: 'B738' }), 8);
});

test('squawk 1200 shows numbers only unless selected; emergencies are coded', () => {
  const vfr = {
    hex: 'a', flight: 'N1', altitude: 1500, speed: 90, squawk: '1200',
  };
  assert.deepEqual(tagLines(vfr), ['015 09']);
  assert.deepEqual(tagLines(vfr, { selected: true }), ['N1', '015 09']);
  for (const [emergency, code] of [['general', 'EM'], ['radio_failure', 'RF'], ['hijack', 'HJ']]) {
    assert.equal(tagLines({ ...vfr, emergency })[0], `N1 ${code}`);
  }
  assert.deepEqual([targetSymbol(vfr, false), targetSymbol(vfr, true), targetSymbol({ squawk: '4521' }), targetSymbol({})],
    ['V', 'square', '*', '+']);
});

const bounds = {
  left: 0, top: 0, right: 400, bottom: 400,
};
const target = (hex, x, y, forced = false) => ({
  hex, x, y, width: 60, height: 28, forced,
});
const apart = (a, b) => a.x + a.width <= b.x || b.x + b.width <= a.x
  || a.y + a.height <= b.y || b.y + b.height <= a.y;

test('blocks of close targets do not cover each other', () => {
  const targets = [target('a', 200, 200), target('b', 205, 205), target('c', 195, 210), target('d', 210, 195)];
  const { blocks } = placeBlocks(targets, bounds, new Map(), 22);
  assert.equal(blocks.size, 4);
  const boxes = [...blocks.values()].map((b) => b.box);
  boxes.forEach((a, i) => boxes.slice(i + 1).forEach((b) => assert.ok(apart(a, b))));
});

test('a block keeps its direction while it works and leaves it when it does not', () => {
  const first = placeBlocks([target('a', 200, 200)], bounds, new Map(), 22);
  assert.deepEqual(first.places.get('a'), { direction: 0, length: 1 });
  const moved = placeBlocks([target('a', 200, 200)], bounds, new Map([['a', { direction: 4, length: 1 }]]), 22);
  assert.equal(moved.places.get('a').direction, 4);
  const edge = placeBlocks([target('a', 395, 200)], bounds, first.places, 22);
  const { box } = edge.blocks.get('a');
  assert.ok(box.x + box.width <= 400);
});

test('selected and emergency blocks always show; others give way', () => {
  const crowd = Array.from({ length: 40 }, (_, i) => target(`t${String(i).padStart(2, '0')}`, 200 + (i % 3), 200));
  crowd.push(target('z', 200, 200, true));
  const { blocks } = placeBlocks(crowd, bounds, new Map(), 22);
  assert.ok(blocks.has('z'));
  assert.ok(blocks.size < crowd.length);
  assert.equal(placeBlocks([], bounds, new Map(), 22).blocks.size, 0);
});

test('blocks avoid the controls', () => {
  const obstacle = blockAt(target('a', 200, 200), { width: 60, height: 28 }, 0, 22).box;
  const { blocks } = placeBlocks([target('a', 200, 200)], { ...bounds, obstacles: [obstacle] }, new Map(), 22);
  assert.ok(apart(blocks.get('a').box, obstacle));
});

test('altitude filter keeps the selected, emergencies and unknown altitude', () => {
  const filter = { low: 20, high: 120 };
  const passes = (item, selected) => passesFilter({ hex: 'a', ...item }, filter, selected);
  assert.equal(passes({ altitude: 2000 }), true);
  assert.equal(passes({ altitude: 12000 }), true);
  assert.equal(passes({ altitude: 12100 }), false);
  assert.equal(passes({ altitude: 1900 }), false);
  assert.equal(passes({ on_ground: true }), false);
  assert.equal(passes({}), true);
  assert.equal(passes({ altitude: 30000 }, 'a'), true);
  assert.equal(passes({ altitude: 30000, emergency: 'general' }), true);
  assert.equal(filterText({ low: 20, high: null }), 'ALT 020–---');
});

test('stored choices fall back when damaged', () => {
  assert.equal(parseLayers('{"e":true,"bcd":"no"}').e, true);
  assert.equal(parseLayers('{"e":true,"bcd":"no"}').bcd, true);
  assert.equal(parseLayers('{').fixes, false);
  assert.deepEqual([null, '0', '2', '7'].map(parseLine), [1, 0, 2, 1]);
  assert.deepEqual([null, '', '45', '-1', 'x'].map(parseBound), [null, null, 45, null, null]);
  assert.equal(layerOf('MODE-C'), 'bcd');
  assert.equal(layerOf('NSA'), 'special');
});

test('history dots are received points about 5 s apart, newest first', () => {
  const points = Array.from({ length: 60 }, (_, t) => ({ t }));
  assert.deepEqual(historyDots(points).map((p) => p.t), [55, 51, 47, 43, 39]);
  const sparse = [{ t: 0 }, { t: 30 }, { t: 31 }];
  assert.deepEqual(historyDots(sparse), [{ t: 0 }]);
  assert.deepEqual([historyDots([]), historyDots(undefined), historyDots([{ t: 1 }])], [[], [], []]);
});

test('direction line is the way flown in the chosen minutes', () => {
  const [e, n] = directionOffset({ track: 90, speed: 120 }, 2);
  near(e, 4);
  near(n, 0);
  for (const [item, minutes] of [[{ speed: 100 }, 1], [{ track: 0 }, 1], [{ track: 0, speed: 0 }, 1], [{ track: 0, speed: 100 }, 0]]) {
    assert.equal(directionOffset(item, minutes), undefined);
  }
});

test('the compass is magnetic when the variation is known', () => {
  const plain = compass(undefined);
  assert.equal(plain.reference, 'TRUE');
  assert.equal(plain.ticks.length, 72);
  assert.deepEqual(plain.ticks.slice(0, 3).map((t) => t.label), ['360', '', '010']);
  const magnetic = compass(15.2);
  assert.equal(magnetic.reference, 'MAG');
  near(magnetic.ticks[0].angle, 15.2);
  near(compass(-10).ticks[0].angle, 350);
  const top = edgePoint(rect, 0);
  assert.deepEqual([top.x, top.y], [200, 0]);
  near(edgePoint(rect, 90).x, 400);
});

test('floor and ceiling labels, and where they go', () => {
  assert.equal(altitudeLabel({ floor: 3000, floor_ref: 'MSL', ceiling: 10000 }), '100/30');
  assert.equal(altitudeLabel({ floor: 0, floor_ref: 'SFC', ceiling: 4100 }), '41/SFC');
  assert.equal(altitudeLabel({ ceiling: 4100 }), '41/---');
  assert.equal(altitudeLabel({}), '');
  assert.equal(altitudeLabel({ floor: 18000, floor_ref: 'STD', ceiling_ref: 'UNL' }), 'UNL/180');
  const square = (r) => [[-r, -r], [r, -r], [r, r], [-r, r], [-r, -r]];
  const { point: [x, y] } = labelPoint([square(10), square(6)]);
  assert.ok(Math.abs(x) > 6 && Math.abs(x) < 10, `${x},${y}`);
  assert.equal(labelPoint([]), undefined);
});

test('map data is projected from lon, lat; without a file it is empty', () => {
  const project = (lat, lon) => [lon, lat];
  assert.equal(prepareMap({ available: false }, project).areas.length, 0);
  assert.equal(prepareMap(undefined, project).fixes.length, 0);
  const map = prepareMap({
    available: true,
    areas: [{ kind: 'B', rings: [[[1, 2], [3, 2], [3, 4], [1, 2]]], ceiling: 10000 }],
    airports: [{ id: 'KXXX', lat: 5, lon: 6, runways: [{ ends: [[1, 1], [2, 2]] }] }],
  }, project);
  assert.deepEqual(map.areas[0].bounds, {
    west: 1, east: 3, south: 2, north: 4,
  });
  assert.equal(map.areas[0].text, '100/---');
  assert.deepEqual(map.airports[0].at, [6, 5]);
  assert.equal(mapAgeDays(0, 57 * 86400e3), 57);
  assert.equal(mapAgeDays(undefined, 0), undefined);
});

const symbolBox = (t) => ({
  x: t.x - 7, y: t.y - 7, width: 14, height: 14,
});

test('a shown block covers no other block or symbol, and its leader crosses none', () => {
  const crowd = Array.from({ length: 30 }, (_, i) => target(
    `t${String(i).padStart(2, '0')}`, 150 + ((i * 37) % 100), 150 + ((i * 53) % 100),
  ));
  const { blocks } = placeBlocks(crowd, bounds, new Map(), 22);
  assert.ok(blocks.size > 0 && blocks.size < crowd.length);
  for (const [hex, { box, end, x, y }] of blocks) {
    for (const other of crowd.filter((t) => t.hex !== hex)) {
      assert.ok(apart(box, symbolBox(other)), `${hex} covers ${other.hex}`);
      // The leader starts 8 px out.
      const share = 8 / Math.hypot(end.x - x, end.y - y);
      const start = { x: x + (end.x - x) * share, y: y + (end.y - y) * share };
      assert.ok(!crosses(start, end, symbolBox(other)), `${hex} crosses ${other.hex}`);
    }
    for (const [name, block] of blocks) {
      if (name !== hex) assert.ok(apart(box, block.box), `${hex} covers ${name}`);
    }
    assert.ok(Math.hypot(end.x - x, end.y - y) <= 44.001);
  }
});

test('symbols of targets without a block are kept clear too', () => {
  const lone = target('a', 200, 200);
  const other = { hex: 'x', x: 235, y: 172 };
  const { blocks } = placeBlocks([lone], { ...bounds, symbols: [lone, other] }, new Map(), 22);
  assert.ok(apart(blocks.get('a').box, symbolBox(other)));
});

test('a segment through a box is found', () => {
  const box = {
    x: 10, y: 10, width: 10, height: 10,
  };
  assert.ok(crosses({ x: 0, y: 15 }, { x: 30, y: 15 }, box));
  assert.ok(crosses({ x: 15, y: 0 }, { x: 15, y: 12 }, box));
  assert.ok(!crosses({ x: 0, y: 0 }, { x: 30, y: 5 }, box));
  assert.ok(!crosses({ x: 0, y: 15 }, { x: 9, y: 15 }, box));
});

test('the dot of an own aircraft takes room on the first line, the same in both phases', () => {
  const item = { hex: 'a00000', flight: 'UAL123', altitude: 21000, speed: 450 };
  assert.equal(tagColumns(item, { own: true }), tagColumns(item, {}) + 1.5);
  // Without a name line the data line is the first.
  const vfr = { hex: 'a00000', squawk: '1200', altitude: 1500, speed: 100 };
  assert.equal(tagColumns(vfr, { own: true }), 'XXX 10'.length + 1.5);
  // A longer second line needs no more room for it.
  const short = { hex: 'a00000', flight: 'N1', altitude: 1500, speed: 100 };
  assert.equal(tagColumns(short, { own: true }), tagColumns(short, {}));
});
