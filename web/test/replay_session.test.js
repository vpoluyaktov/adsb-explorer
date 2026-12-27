import assert from 'node:assert/strict';
import test from 'node:test';
import { BLOCK_S, createSession, parseSpeed } from '../src/replay/session.js';

const BASE = 1767268800;
const tick = () => new Promise((done) => { setImmediate(done); });

const flights = (...points) => ({ flights: [{ id: 1, hex: 'aaaaaa', points }] });
// One aircraft that is received all the time.
const busy = (from, to) => flights(...Array.from({ length: Math.floor((to - from) / 30) + 1 },
  (_, i) => [from + i * 30, 10 + i / 1000, 20, 1000, 0]));

function start(options = {}, answer = busy) {
  const calls = [];
  const session = createSession({
    from: BASE,
    to: BASE + 4 * BLOCK_S,
    load: async (a, b, signal) => {
      calls.push({ a, b, signal });
      return answer(a, b);
    },
    ...options,
  });
  session.ensure();
  return { session, calls };
}

test('asks for blocks of an hour and stands still until they are there', async () => {
  const { session, calls } = start();
  assert.deepEqual(calls.map((c) => [c.a, c.b]), [[BASE, BASE + BLOCK_S]]);
  assert.equal(session.ready(), false);
  session.advance(1);
  assert.equal(session.state.t, BASE);
  await tick();
  session.advance(1);
  assert.equal(session.state.t, BASE + 20);
  assert.equal(session.frame().aircraft.length, 1);
});

test('loads ahead by the speed and drops what is behind', async () => {
  const { session, calls } = start({ speed: 300 });
  await tick();
  session.seek(BASE + 1000);
  session.ensure();
  assert.equal(calls.length, 2);
  await tick();
  session.seek(BASE + 3 * BLOCK_S + 900);
  session.ensure();
  await tick();
  assert.equal(calls.length, 3);
  assert.equal(calls[2].a, BASE + 3 * BLOCK_S);
});

test('stops at the end of the range, and play starts over', async () => {
  const { session } = start({ to: BASE + 100 });
  await tick();
  session.advance(60);
  assert.equal(session.state.t, BASE + 100);
  assert.equal(session.state.playing, false);
  session.play();
  assert.equal(session.state.t, BASE);
});

test('never runs past what is loaded', async () => {
  const { session } = start({ speed: 300 });
  await tick();
  session.advance(1000);
  assert.equal(session.state.t, BASE + 2 * BLOCK_S);
  assert.equal(session.ready(), false);
  assert.equal(session.frame(), undefined);
});

test('skips a quiet time, across ranges, unless switched off', async () => {
  const later = BASE + 2 * BLOCK_S + 100;
  const answer = (a, b) => (later >= a && later < b ? flights([later, 10, 20, 1000, 0]) : flights());
  const { session } = start({}, answer);
  for (let i = 0; i < 4; i += 1) {
    await tick();
    session.advance(0.1);
    session.ensure();
  }
  assert.ok(session.state.t >= later && session.state.t <= later + 4, `t ${session.state.t - later}`);
  assert.deepEqual(session.state.skipped, { from: BASE + 2, to: later, open: false });

  const off = start({ skipQuiet: false }, answer).session;
  await tick();
  off.advance(1);
  assert.equal(off.state.t, BASE + 20);
  assert.equal(off.state.skipped, undefined);
});

test('asks for nothing where the activity has no flight', async () => {
  const counts = [...Array(36).fill(0), ...Array(12).fill(1)];
  const activity = { from: new Date(BASE * 1000).toISOString(), step: 300, counts };
  const { session, calls } = start({ activity });
  assert.equal(calls.length, 0);
  assert.equal(session.ready(), true);
});

test('a failure keeps the time until retry', async () => {
  let fail = true;
  const { session, calls } = start({}, (a, b) => {
    if (fail) throw new Error('HTTP 500');
    return busy(a, b);
  });
  await tick();
  assert.equal(session.state.error, 'HTTP 500');
  session.advance(5);
  session.ensure();
  assert.equal(session.state.t, BASE);
  assert.equal(calls.length, 1);
  fail = false;
  session.retry();
  await tick();
  session.advance(1);
  assert.equal(session.state.t, BASE + 20);
});

test('jumping cancels what is no longer wanted', async () => {
  const { session, calls } = start();
  session.seek(BASE + 2 * BLOCK_S + 1000);
  assert.equal(calls[0].signal.aborted, true);
  session.seek(BASE + 3 * BLOCK_S + 1000);
  session.ensure();
  await tick();
  assert.equal(calls.length, 2);
  assert.equal(calls[1].a, BASE + 3 * BLOCK_S);
});

test('steps a minute and stays inside the range', async () => {
  const { session } = start();
  session.step(-1);
  assert.equal(session.state.t, BASE);
  session.step(1);
  assert.equal(session.state.t, BASE + 60);
});

test('the speed is one of the five, 20 at first', () => {
  assert.equal(parseSpeed(null), 20);
  assert.equal(parseSpeed('300'), 300);
  assert.equal(parseSpeed('7'), 20);
});
