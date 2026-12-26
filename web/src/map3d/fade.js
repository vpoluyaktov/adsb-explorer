// Tracks fade toward their beginning, which shows where they are heading. No DOM access.

// The opacity at the oldest point, as a share of that at the aircraft.
export const FADE_END = 0.18;

// One share per point [x, y], evenly by the distance along the track: FADE_END at the first,
// 1 at the last. A track without length is not faded.
export function fadeAlong(points) {
  let length = 0;
  const along = points.map(([x, y], i) => {
    if (i) length += Math.hypot(x - points[i - 1][0], y - points[i - 1][1]);
    return length;
  });
  return along.map((part) => (length ? FADE_END + (1 - FADE_END) * (part / length) : 1));
}
