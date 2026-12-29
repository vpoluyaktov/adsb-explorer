// Previous and Next in the breakdown of a raw message.
import assert from 'node:assert/strict';
import test from 'node:test';
import {
  addMessages, emptyBuffer, hold, MAX_MESSAGES, neighbours, revealScroll, shownMessages,
} from '../src/raw/buffer.js';
import { bitsOf, contentBits, fieldGroups } from '../src/raw/format.js';
import { createThrottle } from '../src/raw/pacing.js';

const message = (n, icao = 'aaaaaa', kind = 'velocity', t = 1000 + n) => ({
  n, t, icao, kind,
});
// Oldest first, as the server sends them.
const batch = [
  message(1), message(2, 'bbbbbb'), message(3, 'aaaaaa', 'position'), message(4, ''),
  message(5),
];
const buffer = addMessages(emptyBuffer(), batch);
const at = (n) => buffer.messages.find((m) => m.n === n);
const step = (list, current, kind) => {
  const { older, newer } = neighbours(list, current, kind);
  return [older?.n, newer?.n];
};

test('steps go through the messages of one aircraft and stop at the ends', () => {
  assert.deepEqual(step(buffer.messages, at(5)), [3, undefined]);
  assert.deepEqual(step(buffer.messages, at(3)), [1, 5]);
  assert.deepEqual(step(buffer.messages, at(1)), [undefined, 3]);
  assert.deepEqual(step(buffer.messages, at(2)), [undefined, undefined]);
});

test('steps stay within the chosen kind', () => {
  assert.deepEqual(step(buffer.messages, at(5), 'velocity'), [1, undefined]);
  // The kind was chosen after the message was opened.
  assert.deepEqual(step(buffer.messages, at(3), 'velocity'), [1, 5]);
});

test('a message without a sender has no neighbours', () => {
  assert.deepEqual(neighbours(buffer.messages, at(4), ''), {});
  assert.deepEqual(neighbours(buffer.messages, undefined, ''), {});
});

test('messages that arrive while the list is held can be stepped to', () => {
  const later = addMessages(hold(buffer, true), [message(6)]);
  assert.equal(shownMessages(later, {})[0].n, 5);
  assert.deepEqual(step(later.messages, at(5)), [3, 6]);
});

test('an open message that the buffer dropped still steps to the kept ones', () => {
  const many = Array.from({ length: MAX_MESSAGES }, (_, i) => message(100 + i));
  const later = addMessages(buffer, many);
  assert.equal(later.messages.includes(at(5)), false);
  assert.deepEqual(step(later.messages, at(5)), [undefined, 100]);
});

test('a restarted server counts from the start again', () => {
  const later = addMessages(buffer, [message(1, 'aaaaaa', 'velocity', 2000)]);
  assert.deepEqual(step(later.messages, at(5)), [3, 1]);
});

test('the list scrolls only as far as the line needs to show', () => {
  assert.equal(revealScroll(3, 40, 0, 200), 0);
  assert.equal(revealScroll(10, 40, 0, 200), 240);
  assert.equal(revealScroll(2, 40, 400, 200), 80);
});

const field = (from, to) => ({ name: `${from}`, bits: [from, to], value: '0' });
const shape = (hex, df, fields) => fieldGroups(hex, df, fields)
  .map((g) => [g.part, g.text.length, g.fields.map((f) => f.bits[0])]);

test('fields are grouped by the part they start in', () => {
  const long = [field(1, 5), field(6, 8), field(9, 32), field(33, 37), field(89, 112)];
  assert.deepEqual(shape('8D4840D6202CC371C32CE0576098', 17, long), [
    ['format', 2, [1, 6]], ['address', 6, [9]], ['data', 14, [33]], ['checksum', 6, [89]],
  ]);
  // Short, and the address sent in the clear: no content.
  assert.deepEqual(shape('5DAFF077ED6E29', 11, [field(1, 5), field(9, 32), field(33, 56)]), [
    ['format', 2, [1]], ['address', 6, [9]], ['checksum', 6, [33]],
  ]);
  // The address is carried by the check digits.
  assert.deepEqual(shape('02A18398BAE7A5', 0, [field(1, 5), field(20, 32), field(33, 56)]), [
    ['format', 2, [1]], ['data', 6, [20]], ['checksum', 6, [33]],
  ]);
});

test('the content bits are cut at the fields, five colors in turn', () => {
  // DF 17, content bits 33 to 88.
  const hex = '8D4840D6202CC371C32CE0576098';
  const fields = [field(33, 37), field(38, 40), field(41, 46), field(47, 52), field(53, 58),
    field(61, 64), field(89, 112)];
  const { segments, colors } = contentBits(hex, 17, fields);
  assert.equal(segments.map((s) => s.bits).join(''), bitsOf(hex).slice(32, 88));
  assert.deepEqual(segments.map((s) => [s.from, s.bits.length, s.color]), [
    [33, 5, 0], [38, 3, 1], [41, 6, 2], [47, 6, 3], [53, 6, 4], [59, 2, undefined],
    [61, 4, 0], [65, 24, undefined],
  ]);
  assert.equal(colors.get(61), 0);
  assert.equal(colors.has(89), false);
});

test('a message without content has no bits, a short one fewer', () => {
  assert.deepEqual(contentBits('5DAFF077ED6E29', 11, [field(33, 56)]).segments, []);
  const { segments } = contentBits('02A18398BAE7A5', 0, [field(20, 32)]);
  assert.equal(segments.map((s) => s.bits).join(''), bitsOf('A18398'));
});

test('the panel follows the latest at most once a second', (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] });
  let now = 0;
  const applied = [];
  const follow = createThrottle((value) => applied.push(value), 1000, () => now);
  const pass = (ms) => { now += ms; t.mock.timers.tick(ms); };
  follow.offer('a');
  follow.offer('b');
  pass(400);
  follow.offer('c');
  assert.deepEqual(applied, ['a']);
  pass(600);
  assert.deepEqual(applied, ['a', 'c']);
  // A new filter shows at once, and what waited is forgotten.
  follow.offer('d');
  follow.now('e');
  pass(5000);
  assert.deepEqual(applied, ['a', 'c', 'e']);
  // After nothing, the next comes at once.
  follow.now(undefined);
  follow.offer('f');
  assert.deepEqual(applied.slice(3), [undefined, 'f']);
  follow.offer('g');
  follow.cancel();
  pass(5000);
  assert.equal(applied.at(-1), 'f');
});
