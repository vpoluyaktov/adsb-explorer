// Azimuthal equidistant projection around the receiver, true north up, and the view on it.
// Positions are [east, north] in nautical miles; no DOM access.

const EARTH_RADIUS_NM = 6371008.8 / 1852;
const RAD = Math.PI / 180;

export const RANGE = { min: 5, max: 150, initial: 40 };

export const clampRange = (range) => Math.min(RANGE.max, Math.max(RANGE.min, range));

export function projection(center) {
  const sin0 = Math.sin(center.lat * RAD);
  const cos0 = Math.cos(center.lat * RAD);
  return (lat, lon) => {
    const phi = lat * RAD;
    const delta = (lon - center.lon) * RAD;
    const sin = Math.sin(phi);
    const cos = Math.cos(phi);
    const cosC = Math.min(1, Math.max(-1, sin0 * sin + cos0 * cos * Math.cos(delta)));
    const c = Math.acos(cosC);
    const k = c < 1e-9 ? 1 : c / Math.sin(c);
    return [
      EARTH_RADIUS_NM * k * cos * Math.sin(delta),
      EARTH_RADIUS_NM * k * (cos0 * sin - sin0 * cos * Math.cos(delta)),
    ];
  };
}

// How view ({e, n, range}: the point in the middle and the radius shown) lies on rect, the
// free part of the screen ({left, top, right, bottom} in CSS pixels).
export function screenOf(view, rect) {
  const cx = (rect.left + rect.right) / 2;
  const cy = (rect.top + rect.bottom) / 2;
  const scale = Math.max(1, Math.min(rect.right - rect.left, rect.bottom - rect.top) / 2) / view.range;
  return {
    scale,
    cx,
    cy,
    at: ([e, n]) => ({ x: cx + (e - view.e) * scale, y: cy - (n - view.n) * scale }),
    from: ({ x, y }) => [view.e + (x - cx) / scale, view.n - (y - cy) / scale],
  };
}

// The view after zooming by factor (above 1 is closer) keeping what is at point in place.
export function zoomAt(view, rect, point, factor) {
  const range = clampRange(view.range / factor);
  const [e, n] = screenOf(view, rect).from(point);
  const share = range / view.range;
  return { e: e + (view.e - e) * share, n: n + (view.n - n) * share, range };
}

export function panBy(view, rect, dx, dy) {
  const { scale } = screenOf(view, rect);
  // A view already beyond the limit, as for a track far out, may stay there.
  const limit = (value, now) => {
    const most = Math.max(RANGE.max, Math.abs(now));
    return Math.min(most, Math.max(-most, value));
  };
  return { ...view, e: limit(view.e - dx / scale, view.e), n: limit(view.n + dy / scale, view.n) };
}

// The view that shows all of points, for a track: centered on them with some room.
export function viewAround(points) {
  if (!points.length) return undefined;
  const middle = [0, 1].map((k) => {
    const values = points.map((p) => p[k]);
    return [values.reduce((a, b) => Math.min(a, b)), values.reduce((a, b) => Math.max(a, b))];
  });
  const [[west, east], [south, north]] = middle;
  return {
    e: (west + east) / 2,
    n: (south + north) / 2,
    range: clampRange((Math.max(east - west, north - south) / 2) * 1.35),
  };
}

// Distance between range rings.
export function ringStep(range) {
  if (range <= 10) return 2;
  if (range <= 25) return 5;
  if (range <= 60) return 10;
  return 25;
}
