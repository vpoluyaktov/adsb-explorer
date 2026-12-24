import assert from 'node:assert/strict';
import test from 'node:test';
import { MODES, parseMode } from '../src/prefs.js';
import {
  addMessages, emptyBuffer, hold, MAX_MESSAGES, newCount, shownMessages, visibleRange,
} from '../src/raw/buffer.js';
import {
  countShares, isEmergency, kindName, partName, senderName, signalBars, splitHex, timeText,
} from '../src/raw/format.js';

const message = (n, extra = {}) => ({
  n, t: 1000 + n, kind: 'position', icao: 'abc123', ...extra,
});
const batch = (from, to, extra) => Array.from({ length: to - from + 1 }, (_, i) => message(from + i, extra));
const all = { kind: '' };

test('the buffer keeps the newest 1000, newest first', () => {
  let buffer = addMessages(emptyBuffer(), batch(1, 3));
  assert.deepEqual(buffer.messages.map((m) => m.n), [3, 2, 1]);
  buffer = addMessages(buffer, batch(4, 1500));
  assert.equal(buffer.messages.length, MAX_MESSAGES);
  assert.deepEqual([buffer.messages[0].n, buffer.messages.at(-1).n], [1500, 501]);
});

test('messages sent again are left out; a restarted server is taken', () => {
  const buffer = addMessages(emptyBuffer(), batch(1, 5));
  assert.equal(addMessages(buffer, batch(2, 5)), buffer);
  assert.equal(addMessages(buffer, batch(4, 6)).messages.length, 6);
  assert.equal(addMessages(buffer, [{ ...message(1), t: 5000 }]).messages[0].t, 5000);
});

test('a held list stays while what arrives is counted', () => {
  let buffer = hold(addMessages(emptyBuffer(), batch(1, 3)), true);
  buffer = addMessages(buffer, batch(4, 5));
  buffer = addMessages(buffer, batch(6, 6, { kind: 'velocity' }));
  assert.deepEqual(shownMessages(buffer, all).map((m) => m.n), [3, 2, 1]);
  assert.equal(newCount(buffer, all), 3);
  assert.equal(newCount(buffer, { kind: 'velocity' }), 1);
  // Holding again does not move the held place.
  assert.equal(hold(buffer, true), buffer);
  buffer = hold(buffer, false);
  assert.equal(shownMessages(buffer, all).length, 6);
  assert.equal(newCount(buffer, all), 0);
});

test('held before the first message, all that arrives is new', () => {
  const buffer = addMessages(hold(emptyBuffer(), true), batch(1, 4));
  assert.equal(shownMessages(buffer, all).length, 0);
  assert.equal(newCount(buffer, all), 4);
});

test('filters by kind and by the selected aircraft', () => {
  const buffer = addMessages(emptyBuffer(), [
    message(1), message(2, { kind: 'velocity' }), message(3, { icao: 'def456' }), message(4, { icao: undefined }),
  ]);
  assert.deepEqual(shownMessages(buffer, { kind: 'position' }).map((m) => m.n), [4, 3, 1]);
  assert.deepEqual(shownMessages(buffer, { kind: '', hex: 'abc123' }).map((m) => m.n), [2, 1]);
  assert.deepEqual(shownMessages(buffer, { kind: 'velocity', hex: 'def456' }), []);
});

test('only the rows in view, and a few around them, are drawn', () => {
  assert.deepEqual(visibleRange(1000, 60, 0, 300), { first: 0, last: 9 });
  assert.deepEqual(visibleRange(1000, 60, 600, 300), { first: 6, last: 19 });
  assert.deepEqual(visibleRange(3, 60, 0, 300), { first: 0, last: 3 });
  assert.deepEqual(visibleRange(0, 60, 500, 300), { first: 0, last: 0 });
});

test('counts become shares of the busiest kind', () => {
  const shares = countShares({ position: 50, velocity: 25 });
  assert.deepEqual([shares.position, shares.velocity, shares.other], [1, 0.5, 0]);
  assert.equal(countShares(undefined).position, 0);
  assert.deepEqual([kindName('all_call'), kindName('new_kind')], ['Hello', 'Other']);
});

const parts = (hex, df) => splitHex(hex, df).map((p) => `${p.part}:${p.text}`);

test('the hex is split into its parts', () => {
  assert.deepEqual(parts('8D4840D6202CC371C32CE0576098', 17),
    ['format:8D', 'address:4840D6', 'data:202CC371C32CE0', 'checksum:576098']);
  assert.deepEqual(parts('5D4840D6123456', 11), ['format:5D', 'address:4840D6', 'checksum:123456']);
  assert.deepEqual(parts('20000F1F684A6C', 4), ['format:20', 'data:000F1F', 'checksum:684A6C']);
  assert.equal(splitHex('A0001838CA3E51F0A8000047A8D7', 20).map((p) => p.text).join(''),
    'A0001838CA3E51F0A8000047A8D7');
  assert.equal(partName('checksum', 4), 'Check digits and address');
  assert.equal(partName('checksum', 17), 'Check digits');
});

test('signal, sender and time', () => {
  assert.deepEqual([-3, -15, -25, -35, undefined].map(signalBars), [4, 3, 2, 1, 0]);
  const callsigns = new Map([['abc123', 'TEST1']]);
  assert.equal(senderName({ icao: 'abc123' }, callsigns), 'TEST1');
  assert.equal(senderName({ icao: 'def456' }, callsigns), 'DEF456');
  assert.equal(senderName({}, callsigns), 'Unknown');
  assert.match(timeText(1767268800), /^\d\d:\d\d:\d\d$/);
});

test('only messages the server marks are emergencies', () => {
  assert.ok(isEmergency({ emergency: 'general' }));
  assert.ok(!isEmergency({ kind: 'status', text: 'No emergency' }));
});

test('raw is a view that is remembered', () => {
  assert.ok(MODES.includes('raw'));
  assert.equal(parseMode('raw'), 'raw');
});
