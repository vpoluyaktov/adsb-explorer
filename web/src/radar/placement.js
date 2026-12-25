// Where the data blocks go: one of eight directions on a leader line, kept as long as it
// works so that they do not jump. No DOM access.

// In order of preference; y points down.
const DIRECTIONS = [[1, -1], [1, 0], [1, 1], [-1, -1], [-1, 0], [-1, 1], [0, -1], [0, 1]];
const LENGTHS = [1, 2];
// Selected and emergency blocks must show, so they may reach further to find room.
const FORCED_LENGTHS = [1, 2, 3, 4];
// The leader starts this far from the middle of the symbol.
export const LEADER_GAP = 8;
// A target keeps this much around its symbol free.
export const SYMBOL_HALF = 7;
// A new place must be this much better, in square pixels, to be worth a jump.
const JUMP_COST = 60;

const overlap = (a, b) => Math.max(0, Math.min(a.x + a.width, b.x + b.width) - Math.max(a.x, b.x))
  * Math.max(0, Math.min(a.y + a.height, b.y + b.height) - Math.max(a.y, b.y));

export function blockAt(target, size, direction, length) {
  const [dx, dy] = DIRECTIONS[direction];
  const slant = dx && dy ? Math.SQRT1_2 : 1;
  const end = { x: target.x + dx * slant * length, y: target.y + dy * slant * length };
  let x = end.x - size.width / 2;
  if (dx) x = dx > 0 ? end.x + 2 : end.x - 2 - size.width;
  let y = end.y - size.height / 2;
  if (dy) y = dy > 0 ? end.y - 4 : end.y + 4 - size.height;
  return {
    box: {
      x, y, width: size.width, height: size.height,
    },
    end,
  };
}

// Whether the segment from a to b passes through box.
export function crosses(a, b, box) {
  let from = 0;
  let to = 1;
  for (const [start, delta, low, size] of [
    [a.x, b.x - a.x, box.x, box.width], [a.y, b.y - a.y, box.y, box.height],
  ]) {
    if (!delta) {
      if (start <= low || start >= low + size) return false;
    } else {
      const [near, far] = [(low - start) / delta, (low + size - start) / delta].sort((p, q) => p - q);
      from = Math.max(from, near);
      to = Math.min(to, far);
    }
  }
  return from < to;
}

function leaderStart(target, end) {
  const length = Math.hypot(end.x - target.x, end.y - target.y);
  const share = Math.min(1, LEADER_GAP / length);
  return { x: target.x + (end.x - target.x) * share, y: target.y + (end.y - target.y) * share };
}

// targets: [{hex, x, y, width, height, forced}], bounds: {left, top, right, bottom},
// previous: Map of hex to {direction, length} from the last call.
// bounds may carry obstacles, boxes such as controls over the scope, and symbols, the {hex,
// x, y} of every target drawn, also those that get no block.
// Returns {blocks: Map of hex to {box, end, x, y}, places: the Map to pass next time}.
// A block that is not forced is left out unless it has a free place: covering no other block,
// symbol or control, with a leader that crosses none. Forced blocks always show.
export function placeBlocks(targets, bounds, previous, leader) {
  const symbols = (bounds.symbols || targets).map((t) => ({
    hex: t.hex, x: t.x - SYMBOL_HALF, y: t.y - SYMBOL_HALF, width: 2 * SYMBOL_HALF, height: 2 * SYMBOL_HALF,
  }));
  const inside = {
    x: bounds.left, y: bounds.top, width: bounds.right - bounds.left, height: bounds.bottom - bounds.top,
  };
  const blocks = new Map();
  const places = new Map();
  const placed = [];
  // Forced first, then those that already have a place, in a fixed order.
  const rank = (t) => (t.forced ? 0 : 1) * 2 + (previous.has(t.hex) ? 0 : 1);
  const order = [...targets].sort((a, b) => rank(a) - rank(b) || a.hex.localeCompare(b.hex));
  for (const target of order) {
    const score = (place) => {
      const { box, end } = blockAt(target, target, place.direction, place.length * leader);
      const start = leaderStart(target, end);
      let total = (box.width * box.height - overlap(box, inside)) * 3;
      let crossed = 0;
      for (const other of placed) {
        total += overlap(box, other.box);
        if (crosses(start, end, other.box) || crosses(other.start, other.end, box)) crossed += 1;
      }
      for (const obstacle of bounds.obstacles || []) total += overlap(box, obstacle) * 3;
      for (const symbol of symbols) {
        if (symbol.hex === target.hex) continue;
        total += overlap(box, symbol) * 20;
        if (crosses(start, end, symbol)) crossed += 1;
      }
      return {
        ...place, box, end, start, total: total + crossed * JUMP_COST * 2,
      };
    };
    const last = previous.get(target.hex);
    const kept = last && (target.forced || LENGTHS.includes(last.length)) ? score(last) : undefined;
    let best = kept;
    if (!kept || kept.total > 0) {
      let found;
      search: for (const length of target.forced ? FORCED_LENGTHS : LENGTHS) {
        for (let direction = 0; direction < DIRECTIONS.length; direction += 1) {
          const candidate = score({ direction, length });
          if (!found || candidate.total < found.total) found = candidate;
          if (found.total === 0) break search;
        }
      }
      if (!kept || found.total === 0 || found.total + JUMP_COST < kept.total) best = found;
    }
    // A hidden block keeps its direction, to come back on the same side.
    places.set(target.hex, { direction: best.direction, length: best.length });
    if (best.total === 0 || target.forced) {
      placed.push(best);
      blocks.set(target.hex, {
        box: best.box, end: best.end, x: target.x, y: target.y,
      });
    }
  }
  return { blocks, places };
}

const grow = (box, by) => ({
  x: box.x - by, y: box.y - by, width: box.width + 2 * by, height: box.height + 2 * by,
});
// Room a block that was not there a moment ago must have around it, so that one on the edge
// of fitting does not come and go.
const ENTRY_MARGIN = 2;
// A block that lost its place stays away for this many placements, about as many seconds.
const AWAY = 5;

// Blocks for targets that only take the room others leave: each gets a wholly free place or
// none, and keeps the one it had for as long as that stays free. Those shown last time are
// placed first. bounds: as for placeBlocks, and taken, the blocks already placed.
export function fitBlocks(targets, bounds, previous, leader) {
  const symbols = bounds.symbols.map((t) => ({
    hex: t.hex, x: t.x - SYMBOL_HALF, y: t.y - SYMBOL_HALF, width: 2 * SYMBOL_HALF, height: 2 * SYMBOL_HALF,
  }));
  const taken = [...bounds.taken || []].map(({
    box, end, x, y,
  }) => ({ box, end, start: leaderStart({ x, y }, end) }));
  const blocks = new Map();
  const places = new Map();
  const shown = (t) => (previous.get(t.hex)?.shown ? 0 : 1);
  const order = [...targets].sort((a, b) => shown(a) - shown(b) || a.hex.localeCompare(b.hex));
  // Only what a block of this target could reach at all: there can be hundreds of targets,
  // each with many places to try.
  let around = symbols;
  let beside = taken;
  const lookAround = (target) => {
    const far = leader * Math.max(...LENGTHS) + target.width + target.height;
    const area = grow({
      x: target.x, y: target.y, width: 0, height: 0,
    }, far);
    around = symbols.filter((s) => s.hex !== target.hex && overlap(area, s));
    beside = taken.filter((t) => overlap(area, t.box) || crosses(t.start, t.end, area));
  };
  const fit = (target, direction, length, margin) => {
    const { box, end } = blockAt(target, target, direction, length * leader);
    const wide = grow(box, margin);
    if (box.x < bounds.left || box.y < bounds.top || box.x + box.width > bounds.right
      || box.y + box.height > bounds.bottom) return undefined;
    if ((bounds.obstacles || []).some((obstacle) => overlap(wide, obstacle))) return undefined;
    const start = leaderStart(target, end);
    if (around.some((s) => overlap(wide, s) || crosses(start, end, s))) return undefined;
    if (beside.some((t) => overlap(wide, t.box) || crosses(start, end, t.box)
      || crosses(t.start, t.end, box))) return undefined;
    return {
      box, end, start, direction, length,
    };
  };
  for (const target of order) {
    const last = previous.get(target.hex);
    if (last?.wait) {
      places.set(target.hex, { ...last, wait: last.wait - 1 });
      continue;
    }
    lookAround(target);
    let found = last && fit(target, last.direction, last.length, last.shown ? 0 : ENTRY_MARGIN);
    for (let i = 0; !found && i < LENGTHS.length * DIRECTIONS.length; i += 1) {
      found = fit(target, i % DIRECTIONS.length, LENGTHS[Math.floor(i / DIRECTIONS.length)], ENTRY_MARGIN);
    }
    if (!found) {
      if (last) places.set(target.hex, { ...last, shown: false, wait: last.shown ? AWAY : 0 });
      continue;
    }
    places.set(target.hex, { direction: found.direction, length: found.length, shown: true });
    taken.push(found);
    blocks.set(target.hex, {
      box: found.box, end: found.end, x: target.x, y: target.y,
    });
  }
  return { blocks, places };
}
