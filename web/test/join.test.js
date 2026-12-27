import assert from 'node:assert/strict';
import test from 'node:test';
import { assignColors, colorOf } from '../src/colors.js';
import { distanceNm } from '../src/lib.js';
import { splitOnline, withinArea } from '../src/online.js';
import { parseArea } from '../src/prefs.js';
import {
  joinSources, joinTrail, onlineLook, ownLook, trailRuns,
} from '../src/join.js';

// A flight northwards, a point every 10 s.
const point = (t) => ({
  t, lat: 10 + t / 10000, lon: 20, alt: 1000,
});
const span = (from, to, step = 10) => Array.from(
  { length: Math.floor((to - from) / step) + 1 }, (_, i) => point(from + i * step),
);
const marker = (t, more = {}) => ({ hex: 'a', ...point(t), ...more });
const sources = (trail) => trail.map((p) => (p.online ? 'n' : 'o')).join('').replace(/(.)\1*/g, '$1');
const times = (trail, online) => trail.filter((p) => Boolean(p.online) === online).map((p) => p.t);
const looks = (runs) => runs.map((run) => (run.online ? 'online' : 'own'));

test('online, own and online again make one trail; own points win', () => {
  const own = span(1060, 1100);
  const online = span(1002, 1182);
  const trail = joinTrail(own, online, 1182, marker(1182));
  assert.equal(sources(trail), 'non');
  assert.deepEqual(times(trail, false), own.map((p) => p.t));
  for (const t of times(trail, true)) assert.ok(t < 1055 || t > 1105);
  const runs = trailRuns(trail);
  assert.deepEqual(looks(runs), ['online', 'own', 'online']);
  // Unbroken: each run starts where the one before ends.
  runs.slice(1).forEach((run, i) => assert.equal(run.points[0], runs[i].points.at(-1)));
  // Only a piece with two own ends looks own.
  assert.equal(runs[1].points[0].t, 1060);
  assert.equal(runs[1].points.at(-1).t, 1100);
});

test('an own silence over a minute takes online points, a shorter one none', () => {
  const online = span(1012, 1192);
  const long = [...span(1000, 1050), ...span(1150, 1200)];
  const filled = joinTrail(long, online, 1200);
  assert.equal(sources(filled), 'ono');
  assert.deepEqual(looks(trailRuns(filled)), ['own', 'online', 'own']);
  const short = [...span(1000, 1050), ...span(1110, 1200)];
  assert.equal(joinTrail(short, online, 1200), short);
  // Without online points the silence is joined in the own color.
  assert.deepEqual(looks(trailRuns(long)), ['own']);
});

test('where the clocks overlap, online points near an own one are left out', () => {
  const own = span(1100, 1200);
  const trail = joinTrail(own, [point(1094), point(1096), point(1204), point(1206)], 1206,
    marker(1206));
  assert.deepEqual(times(trail, true), [1094, 1206]);
});

test('an online part in the middle stays for ten minutes; a leading one for three', () => {
  const own = [...span(1000, 1020), ...span(1400, 1420)];
  const trail = joinTrail(own, span(1032, 1382, 50), 1430);
  assert.deepEqual(times(trail, true), [1032, 1082, 1132, 1182, 1232, 1282, 1332, 1382]);
  assert.deepEqual(times(joinTrail(span(1400, 1420), span(1000, 1380, 50), 1430), true),
    [1250, 1300, 1350]);
  // Nothing new coming in, they still age.
  assert.deepEqual(times(joinTrail([], span(1000, 1200, 50), 1260, marker(1200)), true),
    [1100, 1150, 1200]);
});

test('nothing lies ahead of the marker', () => {
  // Drawn from own reception: online points newer than the last own one.
  const own = span(1000, 1100);
  assert.equal(joinTrail(own, span(1130, 1190), 1200), own);
  // Drawn as online with a position older than the last own points.
  const trail = joinTrail(own, span(900, 1190, 30), 1100, marker(1045));
  assert.ok(trail.every((p) => p.t <= 1045));
  const ahead = joinTrail([], span(1000, 1200), 1200, marker(1100));
  assert.equal(ahead.at(-1).t, 1100);
});

const sourcesOf = (more) => ({
  own: new Map(), aircraft: [], drawn: [], store: new Map(), now: 1300, ...more,
});

test('both directions, with the colors of each part; unchanged trails stay the same', () => {
  const memory = new Map();
  // An own aircraft heard from 1100 on, and one lost after 1100.
  const input = sourcesOf({
    now: 1200,
    own: new Map([['a', span(1100, 1200)], ['b', span(1000, 1100)]]),
    aircraft: [{ hex: 'a', ...point(1200) }],
    drawn: [marker(1200, { hex: 'b', online: true })],
    store: new Map([['a', span(1022, 1092)], ['b', span(1112, 1192)]]),
  });
  const first = joinSources(input, memory);
  assert.equal(sources(first.trails.get('a')), 'no');
  assert.equal(sources(first.online[0].trail), 'on');
  const again = joinSources(input, memory);
  assert.equal(again.trails.get('a'), first.trails.get('a'));
  assert.equal(again.online[0], first.online[0]);
  const own = ownLook(first.trails, input.aircraft, first.online);
  assert.deepEqual([...own.keys()], ['a', 'b']);
  // Without the online mark, so that it is drawn in its own color.
  assert.deepEqual(own.get('b').item, { hex: 'b', emergency: undefined });
  assert.deepEqual(onlineLook(first.trails, input.aircraft, first.online).map((t) => t.hex),
    ['a', 'b']);
});

test('without online points own trails are as they were; without a marker there is none', () => {
  const own = new Map([['a', span(1000, 1100)], ['gone', span(1000, 1100)]]);
  const aircraft = [{ hex: 'a', ...point(1100) }];
  const result = joinSources(sourcesOf({ own, aircraft }), new Map());
  assert.equal(result.trails.get('a'), own.get('a'));
  assert.deepEqual(result.online, []);
  assert.deepEqual([...ownLook(result.trails, aircraft, []).keys()], ['a']);
  assert.deepEqual(onlineLook(result.trails, aircraft, []), []);
});

test('a trail of an aircraft never heard by this page has its color to itself', () => {
  const lost = assignColors(new Map(), [], ['a00000']);
  const color = lost.get('a00000');
  const present = Array.from({ length: 200 }, (_, i) => `b${i}`)
    .find((hex) => assignColors(new Map(), [hex], []).get(hex) === color);
  assert.notEqual(assignColors(lost, [present], ['a00000']).get(present), color);
});

test('the online area takes those beyond it, and no own aircraft', () => {
  const home = { lat: 10, lon: 20 };
  const near = { hex: 'n', lat: 10.1, lon: 20 };
  const edge = { hex: 'e', lat: 10.5, lon: 20 };
  const far = { hex: 'f', lat: 10.51, lon: 20 };
  const nm = distanceNm(home, edge);
  const own = [{ hex: 'o', lat: 12, lon: 20 }];
  const { listed } = splitOnline(own, withinArea([near, edge, far], home, nm));
  assert.deepEqual(listed.map((item) => item.hex), ['n', 'e']);
  assert.equal(own.length, 1);
  assert.equal(withinArea([far], undefined, 5).length, 1);
});

test('a saved online area that makes no sense is 100 nm', () => {
  assert.equal(parseArea('5'), 5);
  assert.equal(parseArea('45'), 45);
  for (const value of [null, '', 'x', '0', '105', '42', '-5']) assert.equal(parseArea(value), 100);
});

test('a trail from both sources has parts by source and one color', () => {
  const at = (t, lat) => ({ t, lat, lon: 20, alt: 5000 });
  const own = new Map([['a', [at(100, 10), at(110, 10.01)]]]);
  const store = new Map([['a', [at(80, 9.98), at(90, 9.99)]]]);
  const aircraft = [{ hex: 'a', lat: 10.01, lon: 20 }];
  const joined = joinSources({
    own, aircraft, drawn: [], store, now: 110,
  }, new Map());
  const online = onlineLook(joined.trails, aircraft, joined.online);
  const look = ownLook(joined.trails, aircraft, joined.online).get('a');
  assert.deepEqual(online.map(({ hex }) => hex), ['a']);
  assert.deepEqual(trailRuns(online[0].trail).map((run) => run.online), [true, false]);
  const colors = assignColors(new Map(), ['a'], ['a'], ['a']);
  assert.equal(colorOf(colors, online[0]), colorOf(colors, look.item));
});
