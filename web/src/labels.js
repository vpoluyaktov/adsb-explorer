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
