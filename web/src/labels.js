// Aircraft labels, shared by the 2D and 3D maps: what they say and where they go.
import { formatAltitude, label } from './lib.js';

// Extra room around a label that still counts as a click on it.
export const LABEL_MARGIN_PX = 8;

export const labelText = (item) => `${label(item)} · ${formatAltitude(item)}`;

// The box of a label beside an aircraft at anchor, clear pixels off it: to the right, or to
// the left where the right side of a map this wide has no room.
export function placeLabel(anchor, size, width, clear) {
  const right = anchor.x + clear;
  const x = right + size.width <= width - 4
    ? right : Math.max(4, anchor.x - clear - size.width);
  return { x, y: anchor.y - size.height, ...size };
}

// Whether a label beside anchor has to go to the left; one for a point off the map stays put.
export const flipsLeft = (anchor, size, width, clear) => anchor.x <= width
  && placeLabel(anchor, size, width, clear).x < anchor.x;

// Which labels to show: forced ones always, others only where nothing is yet.
export function thinLabels(labels) {
  const placed = [];
  const overlaps = (a, b) => a.x < b.x + b.width && b.x < a.x + a.width
    && a.y < b.y + b.height && b.y < a.y + a.height;
  const shown = new Set();
  for (const forced of [true, false]) {
    for (const item of labels) {
      if (Boolean(item.forced) !== forced) continue;
      if (!forced && placed.some((other) => overlaps(item, other))) continue;
      placed.push(item);
      shown.add(item.hex);
    }
  }
  return shown;
}

// The label at point, where a later box is drawn above an earlier one. A label hit
// directly wins over one that is only within the margin.
export function pickLabel(boxes, point, margin) {
  const within = (box, by) => point.x >= box.x - by && point.x <= box.x + box.width + by
    && point.y >= box.y - by && point.y <= box.y + box.height + by;
  return (boxes.findLast((box) => within(box, 0))
    ?? boxes.findLast((box) => within(box, margin)))?.hex;
}

// Room a label that was not shown a moment ago must have around it, and how long one that
// lost its place stays away: so that one on the edge of fitting does not come and go.
const ENTRY_MARGIN_PX = 3;
export const LABEL_AWAY_MS = 3000;
const CELL_PX = 64;

// Boxes by the cells they touch, so that hundreds of them need not all be compared.
function boxGrid() {
  const cells = new Map();
  const each = (box, visit) => {
    for (let i = Math.floor(box.x / CELL_PX); i <= (box.x + box.width) / CELL_PX; i += 1) {
      for (let j = Math.floor(box.y / CELL_PX); j <= (box.y + box.height) / CELL_PX; j += 1) {
        if (visit(`${i},${j}`)) return true;
      }
    }
    return false;
  };
  return {
    add(box) {
      each(box, (key) => {
        if (!cells.has(key)) cells.set(key, []);
        cells.get(key).push(box);
        return false;
      });
    },
    hits: (box) => each(box, (key) => (cells.get(key) ?? []).some((other) => (
      box.x < other.x + other.width && other.x < box.x + box.width
      && box.y < other.y + other.height && other.y < box.y + box.height))),
  };
}

// Right or left of the aircraft, above or below it; failing those, centred over or under it.
const SIDES = [0, 1, 2, 3, 4, 5];
function sideBox({ anchor, size, clear }, side) {
  if (side > 3) {
    return {
      x: anchor.x - size.width / 2,
      y: side === 4 ? anchor.y - clear - size.height : anchor.y + clear,
      ...size,
    };
  }
  return {
    x: side % 2 ? anchor.x - clear - size.width : anchor.x + clear,
    y: side < 2 ? anchor.y - size.height : anchor.y,
    ...size,
  };
}

// Labels that only take the room others leave: each gets a wholly free place or none, and
// keeps the one it had for as long as that stays free. Those shown last time come first,
// then by rank, the lowest first. items: [{hex, anchor, size, clear, rank}], taken: boxes
// that no label may cover, memory: what the last call returned as such.
// Returns {boxes: Map of hex to box, memory}.
export function fitLabels(items, { width, height, taken }, memory, now) {
  const grid = boxGrid();
  taken.forEach(grid.add);
  const boxes = new Map();
  const next = new Map();
  const was = (item) => (memory.get(item.hex)?.shown ? 0 : 1);
  const order = [...items].sort((a, b) => was(a) - was(b) || a.rank - b.rank
    || a.hex.localeCompare(b.hex));
  const free = (box, margin) => box.x >= 4 && box.x + box.width <= width - 4 && box.y >= 4
    && box.y + box.height <= height && !grid.hits({
    x: box.x - margin, y: box.y - margin, width: box.width + 2 * margin, height: box.height + 2 * margin,
  });
  for (const item of order) {
    const last = memory.get(item.hex);
    if (last && !last.shown && last.until > now) {
      next.set(item.hex, last);
      continue;
    }
    const sides = last ? [last.side, ...SIDES.filter((side) => side !== last.side)] : SIDES;
    const side = sides.find((candidate) => free(sideBox(item, candidate),
      last?.shown && candidate === last.side ? 0 : ENTRY_MARGIN_PX));
    if (side === undefined) {
      next.set(item.hex, {
        side: last?.side ?? 0, shown: false, until: last?.shown ? now + LABEL_AWAY_MS : 0,
      });
      continue;
    }
    const box = sideBox(item, side);
    grid.add(box);
    boxes.set(item.hex, box);
    next.set(item.hex, { side, shown: true });
  }
  return { boxes, memory: next };
}

const overlaps = (a, b) => a.x < b.x + b.width && b.x < a.x + a.width
  && a.y < b.y + b.height && b.y < a.y + a.height;

// Own labels that are not forced. Each has a home, its usual box, and whoever can be there
// without covering a fixed label (forced or gap) or an earlier one is shown, as ever. One
// that was moved aside stays there while that is wholly free. Then those left over take the
// room there is, as online labels do. items in the order of priority: [{hex, anchor, size,
// clear, home}]; fixed and taken (controls, aircraft, receiver) are boxes.
// Returns {boxes: Map of hex to box, memory}.
export function fitOwnLabels(items, {
  width, height, taken, fixed,
}, memory, now) {
  const placed = [...fixed];
  const home = items.filter((item) => {
    if (placed.some((box) => overlaps(box, item.home))) return false;
    placed.push(item.home);
    return true;
  });
  const boxes = new Map();
  const next = new Map();
  const aside = [];
  for (const item of home) {
    const last = memory.get(item.hex);
    const box = last?.shown ? sideBox(item, last.side) : undefined;
    const free = box && box.x >= 4 && box.x + box.width <= width - 4 && box.y >= 4
      && box.y + box.height <= height
      && ![...fixed, ...taken, ...aside, ...home.filter((other) => other !== item).map((o) => o.home)]
        .some((other) => overlaps(box, other));
    if (free) {
      aside.push(box);
      next.set(item.hex, last);
    }
    boxes.set(item.hex, free ? box : item.home);
  }
  const rest = items.filter((item) => !boxes.has(item.hex)).map((item, rank) => ({ ...item, rank }));
  const moved = fitLabels(rest, {
    width, height, taken: [...fixed, ...boxes.values(), ...taken],
  }, memory, now);
  return {
    boxes: new Map([...boxes, ...moved.boxes]),
    memory: new Map([...next, ...moved.memory]),
  };
}

// How much larger aircraft are drawn in the phone layout; see also style.css.
export const PHONE_SCALE = 1.15;

// The square an aircraft symbol takes, half its size to each side.
export const symbolBox = (at, half) => ({
  x: at.x - half, y: at.y - half, width: 2 * half, height: 2 * half,
});
