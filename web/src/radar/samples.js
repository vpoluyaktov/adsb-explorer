// The legend's pictures, drawn by the scope's own functions.
import {
  AREA_STYLES, COLORS, tagFont, drawAirportRing, drawApproach, drawCross, drawFix, drawFlight, drawNavaid, drawTraffic,
  FONT,
} from './draw.js';
import { approachLines } from './approach.js';
import { PARTS, SAMPLE, SAMPLE_TYPE } from './legend.js';
import { blockAt } from './placement.js';
import { DOT_COLUMNS, tagLines, targetSymbol } from './tags.js';

const FONT_SIZE = 12;
const LINE_HEIGHT = 14;

// One target with its data block up and to the right, as the scope draws it.
function drawTarget(context, width, height, {
  item, x, y, color = COLORS.tag, selected = false, dim = false, dots = [], ahead, length = 22,
  emergency = false, near = false, fontSize = FONT_SIZE, bold = true,
}) {
  const lines = tagLines(item, { selected, type: SAMPLE_TYPE, near });
  const lineHeight = fontSize + 2;
  context.font = tagFont(fontSize, bold);
  const size = {
    width: Math.ceil(Math.max(...lines.map((line, i) => context.measureText(line).width
      + (bold && !i ? DOT_COLUMNS * context.measureText('0').width : 0)))) + 2,
    height: lines.length * lineHeight,
  };
  const block = blockAt({ x, y }, size, 0, length);
  const target = {
    hex: item.hex, x, y, color, dim, emergency, blink: 1, near, soft: 1, lines, dots, ahead,
    symbol: targetSymbol(item, selected),
    bold,
  };
  drawTraffic(context, {
    width, height, targets: [target], blocks: new Map([[item.hex, block]]), labels: [], fontSize,
    lineHeight,
  });
  return block;
}

function number(context, n, x, y) {
  context.fillStyle = '#ffd9a0';
  context.beginPath();
  context.arc(x, y, 8, 0, 2 * Math.PI);
  context.fill();
  context.fillStyle = '#000';
  context.font = 'bold 11px system-ui, sans-serif';
  context.textAlign = 'center';
  context.textBaseline = 'middle';
  context.fillText(String(n), x, y + 0.5);
}

export function drawLarge(context, width, height) {
  const at = { x: width * 0.36, y: height * 0.66 };
  const dots = [1, 2, 3, 4, 5].map((i) => ({ x: at.x - i * 15, y: at.y + i * 7 }));
  const ahead = { x: at.x + 118, y: at.y + 8 };
  const block = drawTarget(context, width, height, {
    item: SAMPLE, ...at, dots, ahead, length: 56, fontSize: 18,
  });
  const { box } = block;
  const marks = {
    callsign: [box.x + box.width + 14, box.y + 10],
    altitude: [box.x - 14, box.y + box.height * 0.75],
    speed: [box.x + box.width + 14, box.y + 30],
    dots: [dots[3].x - 6, dots[3].y - 16],
    ahead: [ahead.x + 14, ahead.y],
    leader: [(at.x + block.end.x) / 2 - 16, (at.y + block.end.y) / 2 - 2],
  };
  PARTS.forEach(([part], i) => number(context, i + 1, ...marks[part]));
}

// A target without dots or direction line, small enough for a row of the list.
export const drawSmall = (options) => (context, width, height) => {
  drawTarget(context, width, height, {
    x: 12, y: height - 9, length: 12, fontSize: 10, ...options,
  });
};

export const drawSymbolOnly = (item, selected) => (context, width, height) => {
  drawTraffic(context, {
    width, height, labels: [], blocks: new Map(), fontSize: FONT_SIZE, lineHeight: LINE_HEIGHT,
    targets: [{
      x: width / 2, y: height / 2, dots: [], lines: [], dim: false,
      color: selected ? COLORS.selected : COLORS.tag, symbol: targetSymbol(item, selected), bold: true,
    }],
  });
};

function line(context, color, dash, weight, width, height) {
  context.strokeStyle = color;
  context.lineWidth = weight;
  context.setLineDash(dash);
  context.beginPath();
  context.moveTo(8, height / 2);
  context.lineTo(width - 8, height / 2);
  context.stroke();
  context.setLineDash([]);
}

export const drawArea = (kind) => (context, width, height) => {
  const [color, dash] = AREA_STYLES[kind];
  line(context, color, dash, kind === 'B' ? 1.25 : 1, width, height);
};

function write(context, text, x, y, color) {
  context.fillStyle = color;
  context.font = `10px ${FONT}`;
  context.textAlign = 'left';
  context.textBaseline = 'middle';
  context.fillText(text, x, y);
}

export const drawMark = (mark) => (context, width, height) => {
  const [x, y] = [width / 2 - 12, height / 2];
  context.lineWidth = 1;
  if (mark === 'airport') {
    drawAirportRing(context, x, y);
    write(context, 'KXYZ', x + 6, y + 9, COLORS.map);
  } else if (mark === 'runway') {
    context.strokeStyle = COLORS.map;
    context.lineWidth = 2;
    context.beginPath();
    context.moveTo(x - 12, y + 10);
    context.lineTo(x + 22, y - 10);
    context.moveTo(x + 4, y + 13);
    context.lineTo(x + 36, y - 6);
    context.stroke();
  } else if (mark === 'approach') {
    const screen = { at: ([e, n]) => ({ x: width / 2 + e * 7, y: height / 2 - n * 7 }) };
    const lines = approachLines([[[-0.6, 0], [0.6, 0]]]);
    drawApproach(context, screen, lines, 15);
    context.strokeStyle = COLORS.map;
    context.lineWidth = 2;
    context.beginPath();
    context.moveTo(width / 2 - 4, height / 2);
    context.lineTo(width / 2 + 4, height / 2);
    context.stroke();
  } else if (mark === 'navaid') {
    drawNavaid(context, x, y);
    write(context, 'ABC', x + 7, y - 6, COLORS.dim);
  } else if (mark === 'fix') {
    drawFix(context, x, y);
    write(context, 'FIXAA', x + 6, y, COLORS.dim);
  } else if (mark === 'airway') {
    line(context, COLORS.faint, [], 1, width, height);
  } else if (mark === 'ring') {
    context.strokeStyle = COLORS.faint;
    context.beginPath();
    context.arc(width / 2, height + 26, 50, 1.2 * Math.PI, 1.8 * Math.PI);
    context.stroke();
    write(context, '10', width / 2 + 3, 9, COLORS.dim);
  } else {
    drawCross(context, width / 2, y);
  }
};

export const drawLabel = (text) => (context, width, height) => {
  write(context, text, width / 2 - context.measureText(text).width / 2 - 4, height / 2, COLORS.map);
};

export const drawPast = (context, width, height) => {
  const path = [{ x: 14, y: height - 10 }, { x: 40, y: 12 }, { x: width - 14, y: height / 2 }];
  drawFlight(context, {
    path, color: COLORS.selected, fontSize: 10, width,
    ends: [{ kind: 'start', text: '', ...path[0] }, { kind: 'end', text: '', ...path[2] }],
  });
};
