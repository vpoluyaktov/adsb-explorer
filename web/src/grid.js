// The plain ground shown instead of the street map: green with a square grid. The grid is
// anchored to the world and its spacing doubles or halves with the zoom. No requests.
export const GRID_COLORS = {
  light: { background: '#cfe3c8', line: '#88aa99' },
  dark: { background: '#1e3326', line: '#3f5f4d' },
};
// Cells each way around the center, and how far the center moves before redrawing.
const REACH = 48;
const SNAP = 8;

export const gridColors = (dark) => GRID_COLORS[dark ? 'dark' : 'light'];

const mercatorX = (lon) => (180 + lon) / 360;
const mercatorY = (lat) => (
  (180 - (180 / Math.PI) * Math.log(Math.tan(Math.PI / 4 + (lat * Math.PI) / 360))) / 360
);
const longitude = (x) => x * 360 - 180;
const latitude = (y) => (360 / Math.PI) * Math.atan(Math.exp((180 - y * 360) * (Math.PI / 180))) - 90;

// Grid lines around center as [lon, lat] pairs, for a MapLibre zoom. Cells are square in
// Web Mercator, 128 to 256 pixels wide, and line up with the 2D grid. key changes only
// when the lines do.
export function gridLines(center, zoom) {
  const level = Math.max(0, Math.floor(zoom)) + 2;
  const cell = 2 ** -level;
  const column = Math.round(mercatorX(center.lon) / cell / SNAP) * SNAP;
  const row = Math.round(mercatorY(center.lat) / cell / SNAP) * SNAP;
  const clamp = (value) => Math.min(1, Math.max(0, value));
  const [west, east] = [column - REACH, column + REACH].map((i) => longitude(i * cell));
  const [north, south] = [row - REACH, row + REACH].map((i) => latitude(clamp(i * cell)));
  const lines = [];
  for (let i = -REACH; i <= REACH; i += 1) {
    const lon = longitude((column + i) * cell);
    lines.push([[lon, south], [lon, north]]);
    const y = (row + i) * cell;
    if (y >= 0 && y <= 1) lines.push([[west, latitude(y)], [east, latitude(y)]]);
  }
  return { key: `${level},${column},${row}`, lines };
}
