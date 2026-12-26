// Approach lines: the center line of each runway, extended outward from both ends. Positions
// are [east, north] in nautical miles; no DOM access.

export const APPROACH_NM = 15;
const LONG_EVERY_NM = 5;
// Above this range only the long ticks are drawn.
const ALL_TICKS_RANGE = 30;
// Ends closer than this give no direction.
const SAME_POINT_NM = 0.01;

// runways are pairs of ends. Returns [{from, to, normal, ticks: [{at, long}]}], two for each
// runway with two distinct ends; normal is the unit vector across the line.
export function approachLines(runways) {
  return runways.flatMap((ends) => {
    if (ends?.length !== 2) return [];
    return [[ends[0], ends[1]], [ends[1], ends[0]]].flatMap(([from, other]) => {
      const length = Math.hypot(from[0] - other[0], from[1] - other[1]);
      if (!(length >= SAME_POINT_NM)) return [];
      const [e, n] = [(from[0] - other[0]) / length, (from[1] - other[1]) / length];
      const out = (nm) => [from[0] + e * nm, from[1] + n * nm];
      return [{
        from,
        to: out(APPROACH_NM),
        normal: [-n, e],
        ticks: Array.from({ length: APPROACH_NM }, (_, i) => ({
          at: out(i + 1), long: (i + 1) % LONG_EVERY_NM === 0,
        })),
      }];
    });
  });
}

export const shownTicks = (ticks, range) => (range > ALL_TICKS_RANGE
  ? ticks.filter((tick) => tick.long) : ticks);
