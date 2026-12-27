// Whether a new replay frame is worth drawing. No DOM.
import { distanceNm } from '../lib.js';

const TURN_DEG = 3;
const PLAIN = ['flight', 'registration', 'emergency', 'on_ground', 'type'];
const VALUES = ['altitude', 'speed', 'vert_rate'];

// 'move' if something on a map changed by a pixel or more, 'values' if only figures did,
// which can wait, and '' if nothing visible did. drawn and next are lists of aircraft.
export function changeOf(drawn, next, pixelsPerNm) {
  if (!drawn || drawn.length !== next.length) return 'move';
  let values = false;
  for (let i = 0; i < next.length; i += 1) {
    const [a, b] = [drawn[i], next[i]];
    if (a.hex !== b.hex || PLAIN.some((name) => a[name] !== b[name])) return 'move';
    if (distanceNm(a, b) * pixelsPerNm >= 1) return 'move';
    const turn = Math.abs(((((b.track ?? 0) - (a.track ?? 0)) % 360) + 540) % 360 - 180);
    if (turn >= TURN_DEG || VALUES.some((name) => a[name] !== b[name])) values = true;
  }
  return values ? 'values' : '';
}

// How long until the fastest aircraft has moved a pixel, in seconds of wall time.
export function pixelSeconds(aircraft, speed, pixelsPerNm) {
  const knots = Math.max(0, ...aircraft.map((item) => item.speed ?? 0));
  return knots ? 3600 / (knots * speed * pixelsPerNm) : Infinity;
}
