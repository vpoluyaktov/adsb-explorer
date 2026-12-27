// Canvas drawing of the radar: the map, which changes only with the view and the layers, and
// the traffic over it. Colors from DOT/FAA/TC-08/15, table 1.
import { PROXIMITY_COLOR } from '../proximity.js';
import { shownTicks } from './approach.js';
import { compass, edgePoint, layerOf } from './features.js';
import { LEADER_GAP } from './placement.js';
import { ringStep } from './projection.js';
import { DOT_COLUMNS } from './tags.js';

export const COLORS = {
  background: '#000000',
  map: 'rgb(140 140 140)',
  dim: 'rgb(92 92 92)',
  faint: 'rgb(66 66 66)',
  tag: 'rgb(0 255 0)',
  selected: '#ffffff',
  emergency: 'rgb(255 0 0)',
  line: '#ffffff',
  history: ['rgb(30 80 200)', 'rgb(70 70 170)', 'rgb(50 50 130)', 'rgb(40 40 110)', 'rgb(30 30 90)'],
};
export const FONT = 'ui-monospace, "SF Mono", Menlo, Consolas, "DejaVu Sans Mono", monospace';

// Stroke, dash pattern per kind of area.
export const AREA_STYLES = {
  B: [COLORS.map, []],
  C: [COLORS.map, []],
  D: [COLORS.map, [6, 4]],
  'MODE-C': [COLORS.faint, [2, 6]],
  E: [COLORS.faint, [1, 4]],
  R: [COLORS.dim, [10, 3, 2, 3]],
  P: [COLORS.dim, [10, 3, 2, 3]],
  MOA: [COLORS.dim, [8, 5]],
  W: [COLORS.dim, [8, 5]],
  A: [COLORS.dim, [8, 5]],
  NSA: [COLORS.dim, [3, 3]],
  ARTCC: [COLORS.dim, [14, 6]],
};

// Own aircraft are drawn a little bolder than online ones.
export const tagFont = (size, bold) => `${bold ? 'bold ' : ''}${size}px ${FONT}`;
const STROKES = { own: { symbol: 2, line: 1.5 }, online: { symbol: 1.25, line: 1 } };
const strokes = (target) => (target.bold ? STROKES.own : STROKES.online);

// The map's single marks, which the legend draws with the same functions.
export function drawCross(context, x, y) {
  context.strokeStyle = COLORS.map;
  context.beginPath();
  context.moveTo(x - 5, y);
  context.lineTo(x + 5, y);
  context.moveTo(x, y - 5);
  context.lineTo(x, y + 5);
  context.stroke();
}

export function drawAirportRing(context, x, y) {
  context.strokeStyle = COLORS.map;
  context.lineWidth = 1;
  context.beginPath();
  context.arc(x, y, 3, 0, 2 * Math.PI);
  context.stroke();
}

export function drawNavaid(context, x, y) {
  context.strokeStyle = COLORS.dim;
  context.beginPath();
  for (let i = 0; i < 6; i += 1) {
    const a = (i * Math.PI) / 3;
    context[i ? 'lineTo' : 'moveTo'](x + 5 * Math.cos(a), y + 5 * Math.sin(a));
  }
  context.closePath();
  context.stroke();
  context.fillStyle = COLORS.dim;
  context.fillRect(x - 1, y - 1, 2, 2);
}

export function drawFix(context, x, y) {
  context.strokeStyle = COLORS.dim;
  context.beginPath();
  context.moveTo(x, y - 4);
  context.lineTo(x + 4, y + 3);
  context.lineTo(x - 4, y + 3);
  context.closePath();
  context.stroke();
}

// Dashed center lines with a tick across each mile, longer every 5.
export function drawApproach(context, screen, lines, range) {
  context.strokeStyle = COLORS.map;
  context.lineWidth = 1;
  context.setLineDash([4, 4]);
  context.beginPath();
  for (const { from, to } of lines) trace(context, screen, [from, to]);
  context.stroke();
  context.setLineDash([]);
  context.beginPath();
  for (const { normal: [e, n], ticks } of lines) {
    for (const { at, long } of shownTicks(ticks, range)) {
      const { x, y } = screen.at(at);
      const half = long ? 6 : 3;
      context.moveTo(x - e * half, y + n * half);
      context.lineTo(x + e * half, y - n * half);
    }
  }
  context.stroke();
}

// Names that would cover one already written are left out.
function labeller(context, labels) {
  return (text, x, y, { align = 'left', color = COLORS.dim } = {}) => {
    const width = context.measureText(text).width;
    const left = align === 'center' ? x - width / 2 : x;
    const box = {
      x: left - 2, y: y - 7, width: width + 4, height: 14,
    };
    if (labels.some((other) => overlaps(box, other.box))) return;
    labels.push({
      text, x: left, y, color, box,
    });
  };
}

const overlaps = (a, b) => a.x < b.x + b.width && b.x < a.x + a.width
  && a.y < b.y + b.height && b.y < a.y + a.height;

function trace(context, screen, points) {
  points.forEach((point, i) => {
    const { x, y } = screen.at(point);
    if (i) context.lineTo(x, y);
    else context.moveTo(x, y);
  });
}

function drawCompass(context, rect, magVar, write, covered) {
  const { ticks, reference } = compass(magVar);
  context.strokeStyle = COLORS.map;
  context.setLineDash([]);
  context.lineWidth = 1;
  context.beginPath();
  // Where numbers would touch, the multiples of 30 keep theirs.
  const rank = ({ label }) => (Number(label) % 30 ? 1 : 0);
  for (const { angle, label } of [...ticks].sort((a, b) => rank(a) - rank(b))) {
    const {
      x, y, dx, dy,
    } = edgePoint(rect, angle);
    const size = label ? 7 : 4;
    context.moveTo(x, y);
    context.lineTo(x - dx * size, y - dy * size);
    const at = { x: x - dx * 18, y: y - dy * 15 };
    const hidden = covered.some((box) => overlaps(box, {
      x: at.x - 11, y: at.y - 7, width: 22, height: 14,
    }));
    if (label && !hidden) write(label, at.x, at.y, { align: 'center', color: COLORS.map });
  }
  context.stroke();
  write(reference, rect.right - 46, rect.top + 36, { align: 'center', color: COLORS.map });
}

export function drawMap(context, {
  width, height, rect, screen, view, data, layers, receiver, magVar, covered = [],
}) {
  context.fillStyle = COLORS.background;
  context.fillRect(0, 0, width, height);
  context.textBaseline = 'middle';
  context.lineJoin = 'round';
  // What of the plane the whole canvas shows, to skip the rest.
  const [west, north] = screen.from({ x: 0, y: 0 });
  const [east, south] = screen.from({ x: width, y: height });
  const seen = (b) => b.west <= east && b.east >= west && b.south <= north && b.north >= south;
  const near = ([e, n]) => e >= west && e <= east && n >= south && n <= north;
  const stroke = (color, dash, lines, weight = 1) => {
    context.strokeStyle = color;
    context.lineWidth = weight;
    context.setLineDash(dash);
    context.beginPath();
    for (const line of lines) trace(context, screen, line);
    context.stroke();
  };
  context.font = `10px ${FONT}`;
  const labels = [];
  const write = labeller(context, labels);

  if (layers.airways) {
    for (const airway of data.airways.filter((a) => seen(a.bounds))) {
      stroke(COLORS.faint, [], [airway.points]);
    }
  }
  const areas = data.areas.filter((area) => layers[layerOf(area.kind)] && seen(area.bounds));
  for (const area of areas) {
    const [color, dash] = AREA_STYLES[area.kind] || [COLORS.faint, []];
    stroke(color, dash, area.rings, area.kind === 'B' ? 1.25 : 1);
  }
  context.setLineDash([]);

  if (layers.rings && receiver) {
    const center = screen.at([0, 0]);
    const step = ringStep(view.range);
    context.strokeStyle = COLORS.faint;
    context.lineWidth = 1;
    // As many as reach the farthest corner.
    const reach = Math.max(...[[0, 0], [width, 0], [0, height], [width, height]]
      .map(([x, y]) => Math.hypot(x - center.x, y - center.y))) / screen.scale;
    for (let radius = step; radius <= Math.min(reach, view.range * 2.5); radius += step) {
      context.beginPath();
      context.arc(center.x, center.y, radius * screen.scale, 0, 2 * Math.PI);
      context.stroke();
      // Clear of the compass at the edge.
      const top = center.y - radius * screen.scale - 6;
      if (top > rect.top + 34) write(String(radius), center.x + 3, top, { color: COLORS.dim });
    }
  }

  if (layers.approach) drawApproach(context, screen, data.approaches, view.range);

  if (layers.airports) {
    // Small airports and fixes only near in, where they do not turn into noise.
    const all = view.range <= 30;
    for (const airport of data.airports.filter((a) => (a.major || all) && near(a.at))) {
      const at = screen.at(airport.at);
      stroke(COLORS.map, [], airport.runways, view.range <= 15 ? 2 : 1.25);
      if (!airport.runways.length || view.range > 45) {
        drawAirportRing(context, at.x, at.y);
      }
      write(airport.id, at.x + 6, at.y + 9, { color: COLORS.map });
    }
  }
  context.lineWidth = 1;
  context.setLineDash([]);
  if (layers.navaids) {
    for (const navaid of data.navaids.filter((n) => near(n.at))) {
      const { x, y } = screen.at(navaid.at);
      drawNavaid(context, x, y);
      if (view.range <= 80) write(navaid.id, x + 7, y - 6);
    }
  }
  if (layers.fixes && view.range <= 45) {
    for (const fix of data.fixes.filter((f) => near(f.at))) {
      const { x, y } = screen.at(fix.at);
      drawFix(context, x, y);
      if (view.range <= 15) write(fix.id, x + 6, y);
    }
  }
  for (const area of areas) {
    // Only where the area is wide enough on screen for the text.
    if (!area.spot || area.spot.width * screen.scale < context.measureText(area.text).width + 10) continue;
    const { x, y } = screen.at(area.spot.point);
    write(area.text, x, y, { align: 'center', color: COLORS.map });
  }
  if (receiver) {
    const { x, y } = screen.at([0, 0]);
    drawCross(context, x, y);
  }
  drawCompass(context, rect, magVar, write, covered);
  // Nothing is written half under what covers the scope.
  return labels.filter((label) => !covered.some((box) => overlaps(box, label.box)));
}

function drawSymbol(context, symbol, x, y, color, bold) {
  context.strokeStyle = color;
  context.fillStyle = color;
  context.lineWidth = (bold ? STROKES.own : STROKES.online).symbol;
  if (symbol === 'square') {
    context.strokeRect(x - 5, y - 5, 10, 10);
    context.fillRect(x - 1.5, y - 1.5, 3, 3);
    return;
  }
  if (symbol === '+' || symbol === '*') {
    context.beginPath();
    const arms = symbol === '*' ? 3 : 2;
    for (let i = 0; i < arms; i += 1) {
      const a = (i * Math.PI) / arms + (symbol === '*' ? Math.PI / 6 : 0);
      context.moveTo(x - 5 * Math.cos(a), y - 5 * Math.sin(a));
      context.lineTo(x + 5 * Math.cos(a), y + 5 * Math.sin(a));
    }
    context.stroke();
    return;
  }
  context.font = tagFont(13, bold);
  context.textAlign = 'center';
  context.fillText(symbol, x, y + 0.5);
}

// targets carry their screen position, colors and lines; blocks come from placeBlocks.
function drawTargets(context, targets, blocks, fontSize, lineHeight) {
  for (const target of targets) {
    context.globalAlpha = target.dim ? 0.45 : 1;
    target.dots.forEach((dot, i) => {
      context.fillStyle = COLORS.history[i];
      context.beginPath();
      context.arc(dot.x, dot.y, 2.5, 0, 2 * Math.PI);
      context.fill();
    });
  }
  for (const target of targets) {
    context.globalAlpha = target.dim ? 0.45 : 1;
    if (target.ahead) {
      context.strokeStyle = COLORS.line;
      context.lineWidth = strokes(target).line;
      context.beginPath();
      context.moveTo(target.x, target.y);
      context.lineTo(target.ahead.x, target.ahead.y);
      context.stroke();
    }
  }
  for (const target of targets) {
    const block = blocks.get(target.hex);
    if (!block) continue;
    // An emergency block stays readable: never below 60 %.
    const alpha = (target.dim ? 0.45 : 1) * target.blink;
    context.globalAlpha = target.emergency ? Math.max(0.6, alpha) : alpha;
    const dx = block.end.x - target.x;
    const dy = block.end.y - target.y;
    const length = Math.hypot(dx, dy);
    context.strokeStyle = target.color;
    context.lineWidth = strokes(target).line;
    context.beginPath();
    context.moveTo(target.x + (dx / length) * LEADER_GAP, target.y + (dy / length) * LEADER_GAP);
    context.lineTo(block.end.x, block.end.y);
    context.stroke();
    // A dark backing keeps the text clear of map lines.
    context.fillStyle = 'rgb(0 0 0 / 70%)';
    context.fillRect(block.box.x, block.box.y, block.box.width, block.box.height);
    context.fillStyle = target.color;
    context.font = tagFont(fontSize, target.bold);
    context.textAlign = 'left';
    target.lines.forEach((line, i) => {
      const y = block.box.y + lineHeight * (i + 0.5);
      // CA ends the first line, in red and blinking like an emergency.
      const ca = target.near && i === 0;
      const text = ca ? line.slice(0, -2) : line;
      let x = block.box.x + 1;
      // Own aircraft have a dot before the first line; drawn, so that no font changes it.
      if (target.bold && i === 0) {
        context.beginPath();
        context.arc(x + fontSize * 0.25, y, fontSize * 0.22, 0, 2 * Math.PI);
        context.fill();
        x += DOT_COLUMNS * context.measureText('0').width;
      }
      context.fillText(text, x, y);
      if (!ca) return;
      context.fillStyle = COLORS.emergency;
      context.globalAlpha = Math.max(0.6, target.soft);
      context.fillText('CA', x + context.measureText(text).width, y);
      context.fillStyle = target.color;
      context.globalAlpha = alpha;
    });
  }
  for (const target of targets) {
    context.globalAlpha = target.dim ? 0.45 : 1;
    drawSymbol(context, target.symbol, target.x, target.y, target.color, target.bold);
  }
}

export function drawTraffic(context, {
  width, height, targets, online = [], blocks, labels, fontSize, lineHeight,
}) {
  context.clearRect(0, 0, width, height);
  context.textBaseline = 'middle';
  context.setLineDash([]);
  // Names and compass numbers that no data block covers.
  context.font = `10px ${FONT}`;
  context.textAlign = 'left';
  const covers = [...blocks.values()].map((block) => block.box);
  for (const label of labels) {
    if (covers.some((box) => overlaps(box, label.box))) continue;
    context.fillStyle = label.color;
    context.fillText(label.text, label.x, label.y);
  }
  // Online targets lie under everything of the own receiver.
  drawTargets(context, online, blocks, fontSize, lineHeight);
  drawTargets(context, targets, blocks, fontSize, lineHeight);
  context.globalAlpha = 1;
}

export const GAP_HEIGHT = 16;
const GAP_FONT = `bold 11px ${FONT}`;

// The box of a gap label below the point at.
export function gapBox(context, text, at) {
  context.font = GAP_FONT;
  const width = Math.ceil(context.measureText(text).width) + 8;
  return {
    x: at.x - width / 2, y: at.y, width, height: GAP_HEIGHT,
  };
}

export function drawPairLine(context, a, b) {
  context.setLineDash([]);
  context.strokeStyle = PROXIMITY_COLOR;
  context.lineWidth = 1.5;
  context.beginPath();
  context.moveTo(a.x, a.y);
  context.lineTo(b.x, b.y);
  context.stroke();
}

export function drawGap(context, text, box) {
  context.fillStyle = '#2a1200';
  context.fillRect(box.x, box.y, box.width, box.height);
  context.fillStyle = PROXIMITY_COLOR;
  context.font = GAP_FONT;
  context.textAlign = 'left';
  context.textBaseline = 'middle';
  context.fillText(text, box.x + 4, box.y + box.height / 2 + 0.5);
}

// A past flight: its drawn path, received ends and their labels.
export function drawFlight(context, {
  path, ends, color, fontSize, width,
}) {
  context.setLineDash([]);
  context.strokeStyle = color;
  context.lineWidth = 1.5;
  context.beginPath();
  path.forEach(({ x, y }, i) => context[i ? 'lineTo' : 'moveTo'](x, y));
  context.stroke();
  context.font = `${fontSize}px ${FONT}`;
  context.textBaseline = 'middle';
  context.textAlign = 'left';
  for (const {
    kind, text, x, y,
  } of ends) {
    context.fillStyle = kind === 'start' ? COLORS.background : color;
    context.strokeStyle = color;
    context.lineWidth = 1.5;
    context.beginPath();
    context.arc(x, y, 4.5, 0, 2 * Math.PI);
    context.fill();
    context.stroke();
    const size = context.measureText(text).width;
    const left = x + 9 + size <= width - 4 ? x + 9 : x - 9 - size;
    const top = y + (kind === 'start' ? 12 : -12);
    context.fillStyle = 'rgb(0 0 0 / 75%)';
    context.fillRect(left - 2, top - fontSize / 2 - 2, size + 4, fontSize + 4);
    context.fillStyle = color;
    context.fillText(text, left, top);
  }
}
