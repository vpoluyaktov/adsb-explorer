// Which way an aircraft points, for every view. No DOM access.
import { bearingDeg, distanceNm } from './lib.js';

// Positions closer than this differ by noise as much as by movement.
const MIN_NM = 0.1;
// Older movement says nothing about the present.
const MAX_AGE_S = 120;

// The direction of the newest movement in points, ending at position.
function trailCourse(points, position) {
  if (!points?.length) return undefined;
  const newest = points[points.length - 1].t;
  for (let i = points.length - 1; i >= 0 && newest - points[i].t <= MAX_AGE_S; i -= 1) {
    if (distanceNm(points[i], position) >= MIN_NM) return bearingDeg(points[i], position);
  }
  return undefined;
}

const apart = (a, b) => Math.abs(((((a - b) % 360) + 540) % 360) - 180);

// {deg, source}: 'received', else 'calculated' from the trail, else the 'earlier' one last
// received, else 'unknown' without deg. points is the trail that ends at the aircraft.
export function directionOf(item, points, last) {
  if (Number.isFinite(item.track)) return { deg: item.track, source: 'received' };
  const earlier = last ?? points?.findLast((point) => Number.isFinite(point.track))?.track;
  const course = trailCourse(points, item);
  // Backwards on the ground is a push from the gate, not a turn.
  const pushed = item.on_ground && earlier !== undefined && apart(course, earlier) > 135;
  if (course !== undefined && !pushed) return { deg: course, source: 'calculated' };
  if (earlier !== undefined) return { deg: earlier, source: 'earlier' };
  return { source: 'unknown' };
}

// The direction to draw: the received one, or the one filled in; undefined if unknown.
export const headingOf = (item) => (Number.isFinite(item.track) ? item.track : item.heading);

// Fills heading in where no direction is received. It remembers the received ones while an
// aircraft is in view, and gives the same object for the same item and heading, so that
// nothing is drawn anew for it.
export function createDirector() {
  const received = new Map();
  const filled = new WeakMap();
  const one = (item, points) => {
    if (Number.isFinite(item.track)) {
      received.set(item.hex, item.track);
      return item;
    }
    const { deg } = directionOf(item, points, received.get(item.hex));
    if (deg === undefined) return item;
    let out = filled.get(item);
    if (out?.heading !== deg) {
      out = { ...item, heading: deg };
      filled.set(item, out);
    }
    return out;
  };
  // The list itself when nothing was to be filled in. trailOf gives an item's trail.
  const all = (items, trailOf) => {
    const present = new Set(items.map((item) => item.hex));
    for (const hex of received.keys()) if (!present.has(hex)) received.delete(hex);
    let changed = false;
    const out = items.map((item) => {
      const next = one(item, trailOf(item));
      changed ||= next !== item;
      return next;
    });
    return changed ? out : items;
  };
  return { one, all };
}
