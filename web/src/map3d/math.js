// Pure maths of the 3D view: no three.js, MapLibre or DOM.

export { pickLabel, thinLabels } from '../labels.js';

export const FEET_TO_M = 0.3048;
export const NM_TO_M = 1852;
export const RING_RADII_NM = [5, 10, 25, 50, 100, 150];
const EARTH_CIRCUMFERENCE_M = 2 * Math.PI * 6371008.8;
const MAX_PITCH = (20 * Math.PI) / 180;
const MOVE_MS = 1000;
const MAX_GAP_MS = 5000;

const radians = (degrees) => (degrees * Math.PI) / 180;
const known = (value) => value !== undefined && value !== null;

// Exaggerated height above the flat ground; 0 on the ground and when unknown.
export function heightMeters(feet, onGround, exaggeration) {
  return onGround || !known(feet) ? 0 : feet * FEET_TO_M * exaggeration;
}

// Web Mercator in MapLibre's units: the world is 0..1 and z has the same scale at that latitude.
export function mercator(lon, lat, meters = 0) {
  return {
    x: (180 + lon) / 360,
    y: (180 - (180 / Math.PI) * Math.log(Math.tan(Math.PI / 4 + radians(lat) / 2))) / 360,
    z: meters / (EARTH_CIRCUMFERENCE_M * Math.cos(radians(lat))),
  };
}

// Local frame around an origin: x east, y north, z up, in meters at the origin.
export function makeFrame(lon, lat) {
  const origin = mercator(lon, lat);
  const unit = 1 / (EARTH_CIRCUMFERENCE_M * Math.cos(radians(lat)));
  return {
    origin,
    unit,
    toLocal(toLon, toLat, meters = 0) {
      const point = mercator(toLon, toLat, meters);
      return [(point.x - origin.x) / unit, (origin.y - point.y) / unit, point.z / unit];
    },
  };
}

// Nose-up angle in radians; level when the rate or the speed is unknown.
export function climbPitch(vertRate, speedKt, exaggeration) {
  if (!known(vertRate) || !(speedKt > 0)) return 0;
  const climb = vertRate * FEET_TO_M * exaggeration / 60;
  const angle = Math.atan2(climb, (speedKt * NM_TO_M) / 3600);
  return Math.max(-MAX_PITCH, Math.min(MAX_PITCH, angle));
}

// Where a moving aircraft is drawn at time now. It stops at the received position.
export function positionAt(motion, now) {
  const t = motion.duration ? Math.min(1, Math.max(0, (now - motion.start) / motion.duration)) : 1;
  return motion.to.map((to, i) => motion.from[i] + (to - motion.from[i]) * t);
}

export const isMoving = (motion, now) => now - motion.start < motion.duration;

// The motion after target was received. jump disables interpolation.
export function nextMotion(motion, target, now, jump = false) {
  if (!motion || jump || now - motion.received > MAX_GAP_MS) {
    return { from: target, to: target, start: now, duration: 0, received: now };
  }
  // A repeated position must not restart the movement.
  if (target.every((value, i) => value === motion.to[i])) return { ...motion, received: now };
  return { from: positionAt(motion, now), to: target, start: now, duration: MOVE_MS, received: now };
}

// Gliding is drawn only as often as it can be seen.
export const GLIDE_MIN_MS = 200;
const GLIDE_STEP_PX = 1;

// How long after a frame the next one of the gliding is due, or undefined for none. moving
// has, per aircraft in sight: total, the pixels of its whole movement; left, the pixels still
// to go; ms, the time left for them. The end of a movement that can be seen is always drawn.
export function glideDelay(moving) {
  let wait = Infinity;
  for (const { total, left, ms } of moving) {
    if (total < GLIDE_STEP_PX || !(left > 0) || !(ms > 0)) continue;
    wait = Math.min(wait, left > GLIDE_STEP_PX ? (ms * GLIDE_STEP_PX) / left : ms);
  }
  return wait === Infinity ? undefined : Math.max(GLIDE_MIN_MS, wait);
}

// Altitudes of trail points in feet, gaps filled from the nearest known point; null if none is.
export function fillAltitudes(points) {
  const before = [];
  let last;
  points.forEach((point, i) => {
    if (known(point.alt)) last = i;
    before[i] = last;
  });
  const filled = [];
  let next;
  for (let i = points.length - 1; i >= 0; i -= 1) {
    if (known(points[i].alt)) next = i;
    const near = [before[i], next].filter(known)
      .sort((a, b) => Math.abs(points[a].t - points[i].t) - Math.abs(points[b].t - points[i].t))[0];
    filled[i] = known(near) ? points[near].alt : null;
  }
  return filled;
}

// The hex of the candidate nearest to point, within radius pixels.
export function pickNearest(candidates, point, radius) {
  let best;
  let distance = radius;
  for (const item of candidates) {
    const d = Math.hypot(item.x - point.x, item.y - point.y);
    if (d <= distance) {
      best = item.hex;
      distance = d;
    }
  }
  return best;
}

// Two triangles from the edge a-b, each [x, y, z], down to the ground.
export function wallQuad([ax, ay, az], [bx, by, bz]) {
  return [ax, ay, az, ax, ay, 0, bx, by, 0, ax, ay, az, bx, by, 0, bx, by, bz];
}

// The same for the six vertices of a wall's quad, from its two ends.
export const quadFade = (a, b) => [a, a, b, a, b, b];

// The wall below a trail: triangles, and line segments for the vertical folds. A fold
// stands where the trail enters another square of a gap-sized ground grid, so that old
// folds stay put while the trail grows and is pruned; gap / 2 keeps neighbors apart.
// A fifth element of a point is its share of the opacity, returned per vertex.
export function curtainGeometry(points, gap) {
  const wall = [];
  const posts = [];
  const wallFade = [];
  const postFade = [];
  let square;
  let post;
  points.forEach((point, i) => {
    const [x, y, z] = point;
    const previous = points[i - 1];
    if (previous && (previous[2] > 0 || z > 0)) {
      wall.push(...wallQuad(previous, point));
      if (point[4] !== undefined) wallFade.push(...quadFade(previous[4], point[4]));
    }
    // No fold at an estimated point, marked by a fourth element.
    if (point[3]) return;
    const here = `${Math.floor(x / gap)},${Math.floor(y / gap)}`;
    if (here === square) return;
    square = here;
    if (z <= 0 || (post && Math.hypot(x - post[0], y - post[1]) < gap / 2)) return;
    post = point;
    posts.push(x, y, z, x, y, 0);
    if (point[4] !== undefined) postFade.push(point[4], point[4]);
  });
  return wallFade.length || postFade.length
    ? {
      wall, posts, wallFade, postFade,
    } : { wall, posts };
}

// Screen y where MapLibre's ground ends, which need not be where the camera's horizon is.
// centerY is where the padded map center is; angles are in degrees. MapLibre draws the
// ground a little short of the true horizon, and with the center above the middle of the
// view its far plane ends it lower still.
export function horizonY(centerY, height, fov, pitch) {
  const distance = height / 2 / Math.tan((fov * Math.PI) / 360);
  const tan = (degrees) => Math.tan((degrees * Math.PI) / 180);
  const horizon = distance * Math.min(tan(90 - pitch) * 0.85, tan(89.25 - pitch));
  const offset = centerY - height / 2;
  if (offset >= 0) return centerY - horizon;
  return centerY - distance * Math.tan(Math.atan(horizon / distance) * (1 + offset / horizon));
}

// How much larger than on a phone the aircraft are drawn: by the size of the map, as the
// side of a square of the same area, in CSS pixels.
export function aircraftScale(width, height) {
  const t = Math.min(1, Math.max(0, (Math.sqrt(width * height) - 500) / 550));
  return 1 + 0.8 * t;
}

// Half the length of an aircraft on screen, in CSS pixels, on a small map.
export const AIRCRAFT_PX = 8.5;
// The phone layout draws them a little larger.
export const PHONE_SCALE = 1.15;
// The ring around a selected aircraft, as a share of that half length.
export const RING_SHARE = 1.3;

// That half length for a map of this size; the 2D and 3D maps share it.
export const aircraftPx = (width, height, phone) => AIRCRAFT_PX
  * aircraftScale(width, height) * (phone ? PHONE_SCALE : 1);

// The tilted 3D view shows a model foreshortened, at about half the area of the flat icon of
// the same length. So on a desktop the 2D map draws its icons smaller, to look the same size.
export const DESKTOP_FLAT_SHARE = 0.73;
export const flatAircraftPx = (width, height, phone) => aircraftPx(width, height, phone)
  * (phone ? 1 : DESKTOP_FLAT_SHARE);

// Points of a ground circle as [lon, lat].
export function circlePoints(center, radiusNm, steps = 72) {
  const angle = (radiusNm * NM_TO_M) / 6371008.8;
  const lat1 = radians(center.lat);
  return Array.from({ length: steps + 1 }, (_, i) => {
    const bearing = (2 * Math.PI * i) / steps;
    const lat2 = Math.asin(Math.sin(lat1) * Math.cos(angle)
      + Math.cos(lat1) * Math.sin(angle) * Math.cos(bearing));
    const dLon = Math.atan2(Math.sin(bearing) * Math.sin(angle) * Math.cos(lat1),
      Math.cos(angle) - Math.sin(lat1) * Math.sin(lat2));
    return [center.lon + (dLon * 180) / Math.PI, (lat2 * 180) / Math.PI];
  });
}

// A point relative to the ground center, in MapLibre's world pixels at zoom 0.
export function worldOffset(center, lon, lat, meters = 0) {
  const from = mercator(center.lon, center.lat);
  const to = mercator(lon, lat, meters);
  return { east: (to.x - from.x) * 512, north: (from.y - to.y) * 512, up: to.z * 512 };
}

// The closest zoom at which all points and the center fit box, for a camera looking north
// that is tilted by pitch. anchorY is where the center then has to be on screen.
export function fitCamera(points, {
  pitch, fov, width, height, box,
}) {
  const distance = height / 2 / Math.tan(radians(fov) / 2);
  const sin = Math.sin(radians(pitch));
  const cos = Math.cos(radians(pitch));
  const views = [{ east: 0, north: 0, up: 0 }, ...points].map(({ east, north, up }) => ({
    right: east,
    above: north * cos + up * sin,
    deeper: north * sin - up * cos,
  }));
  // Widest scale allowed sideways, and without coming too close to the camera.
  const halfWidth = Math.min(width / 2 - box.left, box.right - width / 2);
  let high = 2 ** 12;
  for (const { right, deeper } of views) {
    const sideways = Math.abs(right) * distance - halfWidth * deeper;
    if (sideways > 0) high = Math.min(high, (halfWidth * distance) / sideways);
    if (deeper < 0) high = Math.min(high, (0.7 * distance) / -deeper);
  }
  const extent = (scale) => {
    const ys = views.map(({ above, deeper }) => (
      (-above * scale * distance) / (distance + scale * deeper)
    ));
    return [Math.min(...ys), Math.max(...ys)];
  };
  const room = box.bottom - box.top;
  let low = 0;
  let scale = high;
  for (let i = 0; i < 50; i += 1) {
    const [min, max] = extent(scale);
    if (max - min <= room) low = scale;
    else high = scale;
    scale = (low + high) / 2;
  }
  const [min, max] = extent(low);
  return { zoom: Math.log2(low), anchorY: box.top - min + (room - (max - min)) / 2 };
}

// Scale that gives one model unit the wanted size on screen at a view depth.
export function modelScale(pixels, depth, focal, viewportHeight, unitLength) {
  return (pixels * depth) / (focal * (viewportHeight / 2) * unitLength);
}
