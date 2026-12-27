// All coordinates are synthetic.
import assert from 'node:assert/strict';
import { test } from 'node:test';

import {
  FEET_TO_M, NM_TO_M, RING_RADII_NM, aircraftPx, aircraftScale, flatAircraftPx, circlePoints, climbPitch, glideDelay, fillAltitudes, heightMeters, isMoving,
  fitCamera, makeFrame, mercator, modelScale, nextMotion, pickNearest, positionAt, thinLabels,
  worldOffset,
} from '../src/map3d/math.js';
import { EXAGGERATION, load, parseExaggeration, parseMode, save } from '../src/prefs.js';
import { distanceNm } from '../src/lib.js';

const close = (actual, expected, tolerance = 1e-6) => assert.ok(
  Math.abs(actual - expected) <= tolerance, `${actual} is not within ${tolerance} of ${expected}`,
);
const degrees = (radians) => (radians * 180) / Math.PI;

test('height is exaggerated; ground and unknown are at ground level', () => {
  close(heightMeters(1000, false, 3), 1000 * FEET_TO_M * 3);
  assert.equal(heightMeters(1000, true, 3), 0);
  for (const feet of [undefined, null, 0]) assert.equal(heightMeters(feet, false, 3), 0);
  assert.ok(heightMeters(-100, false, 1) < 0);
});

test('local frame: meters east, north and up of the origin', () => {
  assert.deepEqual(mercator(0, 0), { x: 0.5, y: 0.5, z: 0 });
  const frame = makeFrame(10, 45);
  frame.toLocal(10, 45).forEach((value) => close(value, 0));
  const [x, y, z] = frame.toLocal(10.01, 45.01, 1000);
  const origin = { lat: 45, lon: 10 };
  close(x, distanceNm(origin, { lat: 45, lon: 10.01 }) * NM_TO_M, 1);
  close(y, distanceNm(origin, { lat: 45.01, lon: 10 }) * NM_TO_M, 1);
  close(z, 1000, 0.5);
});

test('climb pitch is clamped to 20 degrees and level when unknown', () => {
  assert.ok(climbPitch(500, 300, 1) > 0);
  assert.ok(climbPitch(-500, 300, 1) < 0);
  assert.ok(climbPitch(500, 300, 3) > climbPitch(500, 300, 1));
  close(degrees(climbPitch(100000, 100, 3)), 20);
  close(degrees(climbPitch(-100000, 100, 3)), -20);
  for (const [rate, speed] of [[undefined, 100], [null, 100], [500, undefined], [500, 0], [0, 100]]) {
    assert.equal(climbPitch(rate, speed, 3), 0, `${rate} ${speed}`);
  }
});

test('movement takes about a second and never extrapolates', () => {
  const first = nextMotion(undefined, [0, 0, 0], 1000);
  assert.deepEqual(positionAt(first, 1000), [0, 0, 0]);
  assert.equal(isMoving(first, 1000), false);

  const move = nextMotion(first, [10, 20, 30], 2000);
  assert.deepEqual(positionAt(move, 1500), [0, 0, 0]);
  assert.deepEqual(positionAt(move, 2500), [5, 10, 15]);
  assert.deepEqual(positionAt(move, 3000), [10, 20, 30]);
  assert.deepEqual(positionAt(move, 60000), [10, 20, 30]);
  assert.equal(isMoving(move, 2999), true);
  assert.equal(isMoving(move, 3000), false);

  // A repeated position neither restarts the movement nor counts as a gap.
  const same = nextMotion(move, [10, 20, 30], 2500);
  assert.deepEqual(positionAt(same, 2500), [5, 10, 15]);
  assert.equal(same.received, 2500);

  // A new position starts where the aircraft is drawn.
  assert.deepEqual(nextMotion(move, [15, 0, 0], 2500).from, [5, 10, 15]);
});

test('no interpolation after a gap over 5 s or when a jump is asked for', () => {
  const first = nextMotion(undefined, [0], 0);
  assert.equal(nextMotion(first, [8], 5000).duration, 1000);
  assert.deepEqual(positionAt(nextMotion(first, [8], 5001), 5001), [8]);
  assert.deepEqual(positionAt(nextMotion(first, [8], 1000, true), 1000), [8]);
});

test('trail altitudes are filled from the nearest known point', () => {
  const p = (t, alt) => ({ t, alt });
  assert.deepEqual(fillAltitudes([]), []);
  assert.deepEqual(fillAltitudes([p(1), p(2)]), [null, null]);
  assert.deepEqual(fillAltitudes([p(1), p(2, 500), p(3)]), [500, 500, 500]);
  // Nearest in time, and ground level (0) is a known altitude.
  assert.deepEqual(fillAltitudes([p(0, 0), p(1), p(9), p(10, 1000)]), [0, 0, 1000, 1000]);
});

test('picking takes the nearest aircraft within the radius', () => {
  const list = [{ hex: 'far', x: 20, y: 0 }, { hex: 'near', x: 0, y: 5 }];
  assert.equal(pickNearest(list, { x: 0, y: 0 }, 30), 'near');
  assert.equal(pickNearest(list, { x: 50, y: 0 }, 30), 'far');
  assert.equal(pickNearest(list, { x: 51, y: 0 }, 30), undefined);
  assert.equal(pickNearest([], { x: 0, y: 0 }, 30), undefined);
});

test('labels are thinned, but selected and emergency ones always show', () => {
  const box = (hex, x, forced = false) => ({ hex, x, y: 0, width: 10, height: 10, forced });
  assert.deepEqual([...thinLabels([])], []);
  assert.deepEqual([...thinLabels([box('a', 0), box('b', 5), box('c', 10)])].sort(), ['a', 'c']);
  // A forced label wins even when it comes later, and two forced ones both show.
  assert.deepEqual([...thinLabels([box('a', 0), box('b', 5, true), box('c', 6, true)])].sort(), ['b', 'c']);
});

test('ground rings have the right radius and close', () => {
  assert.deepEqual(RING_RADII_NM, [5, 10, 25, 50, 100, 150]);
  const center = { lat: 60, lon: 10 };
  const points = circlePoints(center, 50, 8);
  assert.equal(points.length, 9);
  for (const [lon, lat] of points) close(distanceNm(center, { lat, lon }), 50, 1e-6);
  close(points[0][0], points[8][0]);
  close(points[0][1], points[8][1]);
});

test('world offset is in MapLibre pixels at zoom 0, east and north positive', () => {
  const offset = worldOffset({ lat: 0, lon: 0 }, 1, 1);
  close(offset.east, 512 / 360);
  close(offset.north, 512 / 360, 1e-3);
  assert.equal(offset.up, 0);
  assert.ok(worldOffset({ lat: 0, lon: 0 }, 0, 0, 1000).up > 0);
});

// Pinhole camera looking north, tilted by pitch, height / 2 / tan(fov / 2) from the center.
function project({ east, north, up }, fit, { pitch, fov, width, height }) {
  const rad = Math.PI / 180;
  const distance = height / 2 / Math.tan((fov * rad) / 2);
  const scale = 2 ** fit.zoom;
  const sin = Math.sin(pitch * rad);
  const cos = Math.cos(pitch * rad);
  const depth = distance + scale * (north * sin - up * cos);
  return {
    x: width / 2 + (east * scale * distance) / depth,
    y: fit.anchorY - ((north * cos + up * sin) * scale * distance) / depth,
  };
}

test('the camera fit keeps every point and the center in the box, tightly', () => {
  const view = {
    pitch: 60, fov: 36.87, width: 390, height: 700,
    box: { left: 30, right: 360, top: 56, bottom: 500 },
  };
  const sets = {
    ring: [[1, 0, 0], [0, 1, 0], [-1, 0, 0], [0, -1, 0]],
    wide: [[3, 0, 0], [-3, 0, 0]],
    tall: [[0, 0.1, 2]],
    'one side': [[0.5, 1, 0.2]],
  };
  for (const [name, set] of Object.entries(sets)) {
    const points = set.map(([east, north, up]) => ({ east, north, up }));
    const fit = fitCamera(points, view);
    const screen = [{ east: 0, north: 0, up: 0 }, ...points].map((p) => project(p, fit, view));
    const { box } = view;
    for (const { x, y } of screen) {
      assert.ok(x >= box.left - 0.5 && x <= box.right + 0.5, `${name}: x ${x}`);
      assert.ok(y >= box.top - 0.5 && y <= box.bottom + 0.5, `${name}: y ${y}`);
    }
    const xs = screen.map((p) => p.x);
    const ys = screen.map((p) => p.y);
    const sideways = Math.min(Math.min(...xs) - box.left, box.right - Math.max(...xs));
    const vertical = Math.max(...ys) - Math.min(...ys);
    assert.ok(sideways < 1 || box.bottom - box.top - vertical < 1, `${name}: not tight`);
  }
});

test('the camera fit stays finite without points', () => {
  const fit = fitCamera([], {
    pitch: 60, fov: 36.87, width: 390, height: 700, box: { left: 30, right: 360, top: 56, bottom: 500 },
  });
  assert.ok(Number.isFinite(fit.zoom) && Number.isFinite(fit.anchorY), JSON.stringify(fit));
});

test('model scale keeps the size on screen', () => {
  close(modelScale(10, 200, 2, 800, 1), 2 * modelScale(10, 100, 2, 800, 1));
});

test('remembered choices are validated', () => {
  assert.equal(parseMode('3d'), '3d');
  for (const value of ['2d', null, '', 'x']) assert.equal(parseMode(value), '2d');
  assert.equal(EXAGGERATION.initial, 3);
  for (const [value, expected] of [['1', 1], ['10', 10], ['4.4', 4], [null, 3], ['', 3], ['0', 3], ['11', 3], ['x', 3]]) {
    assert.equal(parseExaggeration(value), expected, String(value));
  }
});

test('unavailable storage does not break the app', (t) => {
  t.mock.method(console, 'warn', () => {});
  const stored = new Map();
  globalThis.window = {
    localStorage: { getItem: (k) => stored.get(k) ?? null, setItem: (k, v) => stored.set(k, String(v)) },
  };
  t.after(() => { delete globalThis.window; });
  save('mode', '3d');
  assert.equal(load('mode'), '3d');
  globalThis.window = { get localStorage() { throw new Error('denied'); } };
  assert.equal(load('mode'), null);
  assert.doesNotThrow(() => save('mode', '2d'));
});

test('aircraft grow with the area of the map, from phone size to 1.8 times', () => {
  for (const [w, h] of [[0, 0], [390, 640], [430, 560], [500, 500]]) assert.equal(aircraftScale(w, h), 1);
  close(aircraftScale(775, 775), 1.4);
  for (const [w, h] of [[1050, 1050], [1400, 900], [3840, 2160]]) close(aircraftScale(w, h), 1.8);
  assert.equal(aircraftScale(900, 600), aircraftScale(600, 900));
  let previous = 1;
  for (let side = 0; side <= 1600; side += 50) {
    const scale = aircraftScale(side, side);
    assert.ok(scale >= previous && scale <= 1.8, `${side}: ${scale}`);
    previous = scale;
  }
});

test('2D and 3D aircraft share their size: length on a phone and on a large map', () => {
  close(2 * aircraftPx(390, 640, true), 19.55);
  close(2 * aircraftPx(390, 640, false), 17);
  close(2 * aircraftPx(1400, 900, false), 30.6);
});

test('the next glide frame is due when the fastest plane has moved a pixel', () => {
  const plane = (total, left, ms) => ({ total, left, ms });
  assert.equal(glideDelay([]), undefined);
  // 2 px in a second: every half second; the faster one sets the pace.
  assert.equal(glideDelay([plane(2, 2, 1000)]), 500);
  assert.equal(glideDelay([plane(2, 2, 1000), plane(4, 4, 1000)]), 250);
  // Never sooner than 200 ms.
  assert.equal(glideDelay([plane(60, 60, 1000)]), 200);
  // Too slow to see: only the data is drawn.
  assert.equal(glideDelay([plane(0.4, 0.4, 1000), plane(0, 0, 1000)]), undefined);
  // Less than a pixel to go of a movement that is seen: the end is still drawn.
  assert.equal(glideDelay([plane(3, 0.5, 300)]), 300);
  assert.equal(glideDelay([plane(3, 0.5, 40)]), 200);
  // Arrived.
  assert.equal(glideDelay([plane(3, 0, 300), plane(3, 1, 0)]), undefined);
});

test('the flat icon is smaller on a desktop only', () => {
  for (const [w, h] of [[390, 640], [1400, 900]]) {
    assert.equal(flatAircraftPx(w, h, true), aircraftPx(w, h, true));
    close(flatAircraftPx(w, h, false), 0.73 * aircraftPx(w, h, false));
  }
});
