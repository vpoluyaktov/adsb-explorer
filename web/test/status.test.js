import assert from 'node:assert/strict';
import { test } from 'node:test';
import { prepareMap } from '../src/radar/airspace.js';
import { approachLines, shownTicks } from '../src/radar/approach.js';
import { parseLayers } from '../src/radar/features.js';
import { poller } from '../src/radar/poll.js';
import { projection } from '../src/radar/projection.js';
import { pressureText, statusLines, utcTime } from '../src/radar/status.js';

const close = (a, b, within = 1e-6) => assert.ok(Math.abs(a - b) < within, `${a} is not ${b}`);
const bearing = ([e1, n1], [e2, n2]) => ((Math.atan2(e2 - e1, n2 - n1) * 180) / Math.PI + 360) % 360;
const distance = ([e1, n1], [e2, n2]) => Math.hypot(e2 - e1, n2 - n1);

test('approach lines run outward from both ends, with a tick every mile', () => {
  // A runway toward 060, not north-south.
  const a = [1, 2];
  const b = [1 + Math.sin(Math.PI / 3), 2 + Math.cos(Math.PI / 3)];
  const [fromA, fromB] = approachLines([[a, b]]);
  close(bearing(fromA.from, fromA.to), 240);
  close(bearing(fromB.from, fromB.to), 60);
  for (const line of [fromA, fromB]) {
    close(distance(line.from, line.to), 15);
    assert.equal(line.ticks.length, 15);
    line.ticks.forEach((tick, i) => {
      close(distance(line.from, tick.at), i + 1);
      close(bearing(line.from, tick.at), bearing(line.from, line.to));
      assert.equal(tick.long, [5, 10, 15].includes(i + 1));
    });
    const [e, n] = line.normal;
    close(e * (line.to[0] - line.from[0]) + n * (line.to[1] - line.from[1]), 0);
    close(Math.hypot(e, n), 1);
  }
});

test('the order of the ends makes no difference', () => {
  const [a, b] = [[0, 0], [1, -1]];
  const lines = (pair) => approachLines([pair]).map(({ from, to }) => [...from, ...to].join()).sort();
  assert.deepEqual(lines([a, b]), lines([b, a]));
});

test('a runway without two distinct ends is skipped', () => {
  assert.deepEqual(approachLines([[[1, 1], [1, 1]], [[1, 1]], [], undefined]), []);
});

test('zoomed out only every fifth tick is drawn', () => {
  const [line] = approachLines([[[0, 0], [1, 0]]]);
  assert.equal(shownTicks(line.ticks, 30).length, 15);
  assert.equal(shownTicks(line.ticks, 31).length, 3);
});

test('only the primary airport has approach lines, along its true bearing', () => {
  const runway = { ends: [[20.1, 10.1], [20.13, 10.12]] };
  const project = projection({ lat: 10, lon: 20 });
  const airport = (more) => ({
    id: 'KXXX', lat: 10.1, lon: 20.1, runways: [runway], ...more,
  });
  const map = (airports) => prepareMap({ available: true, airports }, project).approaches;
  assert.equal(map([airport({})]).length, 0);
  const lines = map([airport({}), airport({ primary: true })]);
  assert.equal(lines.length, 2);
  const along = bearing(...runway.ends.map(([lon, lat]) => project(lat, lon)));
  close(bearing(lines[1].from, lines[1].to), along);
});

test('the approach layer is on also with saved choices', () => {
  assert.equal(parseLayers('{"fixes":true,"airports":false}').approach, true);
  assert.equal(parseLayers('{"approach":false}').approach, false);
});

const weather = { available: true, station: 'KXXX', altimeter: 29.9 };

test('the status block', () => {
  const now = Date.UTC(2026, 0, 1, 8, 5, 3);
  assert.equal(utcTime(now), '0805/03');
  assert.equal(pressureText(weather), 'XXX 29.90');
  assert.equal(pressureText({ ...weather, station: 'PXXX' }), 'PXXX 29.90');
  assert.equal(pressureText({ available: false }), '');
  assert.equal(pressureText(undefined), '');
  const texts = (more) => statusLines({
    now, weather, range: 39.6, filter: { low: null, high: null }, past: false, ...more,
  }).map((line) => line.text);
  assert.deepEqual(texts(), ['0805/03', 'XXX 29.90', '40NM']);
  assert.deepEqual(texts({ filter: { low: 0, high: 120 } }), ['0805/03', 'XXX 29.90', '40NM', '000 120']);
  assert.deepEqual(texts({ filter: { low: 50, high: null }, weather: undefined }), ['0805/03', '40NM', '050 999']);
  assert.deepEqual(texts({ past: true, filter: { low: 0, high: 120 } }), ['40NM']);
});

test('the weather is asked for at once, 10 s later and then every 5 minutes', (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  let asked = 0;
  const poll = poller(() => { asked += 1; });
  const after = (ms) => {
    t.mock.timers.tick(ms);
    return asked;
  };
  poll.start();
  assert.equal(asked, 1);
  assert.equal(after(9999), 1);
  assert.equal(after(1), 2);
  assert.equal(after(299999), 2);
  assert.equal(after(1), 3);
  assert.equal(after(300000), 4);
  // Hidden: nothing. Visible again: at once and 10 s later, without a second series.
  poll.stop();
  assert.equal(after(3600000), 4);
  poll.start();
  poll.start();
  assert.equal(asked, 6);
  assert.equal(after(10000), 7);
  assert.equal(after(300000), 8);
  poll.stop();
});
