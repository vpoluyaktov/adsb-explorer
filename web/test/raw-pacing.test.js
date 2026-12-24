import assert from 'node:assert/strict';
import { beforeEach, mock, test } from 'node:test';
import { addedAbove } from '../src/raw/buffer.js';
import {
  backoff, createGrace, createPacer, GRACE_MS, joinBatches, MAX_RETRY_MS, PUBLISH_MS, STEADY_MS,
} from '../src/raw/pacing.js';

const message = (n, extra) => ({ n, t: n, ...extra });
const batch = (...ns) => ({ state: 'ok', messages: ns.map((n) => message(n)) });
const numbers = (b) => b.messages.map((m) => m.n);

beforeEach(() => {
  mock.timers.reset();
  mock.timers.enable({ apis: ['setTimeout', 'Date'] });
});

test('the back-off grows until a connection has stayed up', () => {
  let retry = 1000;
  const delays = [0, 20, 0, 500, 0, 0, 0].map((upMs) => {
    const step = backoff(retry, upMs);
    retry = step.next;
    return step.delay;
  });
  assert.deepEqual(delays, [1000, 2000, 4000, 8000, 16000, MAX_RETRY_MS, MAX_RETRY_MS]);
  assert.deepEqual(backoff(retry, STEADY_MS), { delay: 1000, next: 2000 });
});

test('a loss shows only once it has lasted', () => {
  const expire = mock.fn();
  const grace = createGrace(expire);
  grace.lose();
  mock.timers.tick(GRACE_MS - 1);
  grace.recover();
  mock.timers.tick(GRACE_MS);
  assert.equal(expire.mock.callCount(), 0);
  grace.lose();
  mock.timers.tick(GRACE_MS - 1000);
  grace.lose();
  mock.timers.tick(1000);
  assert.equal(expire.mock.callCount(), 1, 'a second loss does not restart the wait');
});

test('batches are published at most once a second, the first messages at once', () => {
  const published = [];
  const pacer = createPacer((b) => published.push(numbers(b)), () => !published.flat().length);
  pacer.add(batch(1));
  assert.deepEqual(published, [[1]]);
  pacer.add(batch(2));
  pacer.add(batch(3));
  assert.equal(published.length, 1);
  mock.timers.tick(PUBLISH_MS);
  assert.deepEqual(published, [[1], [2, 3]]);
  pacer.add(batch(4), true);
  assert.deepEqual(published.at(-1), [4]);
  mock.timers.tick(PUBLISH_MS * 3);
  assert.equal(published.length, 3, 'nothing pending, nothing published');
});

test('flush empties the pacer and leaves no timer behind', () => {
  const published = [];
  const pacer = createPacer((b) => published.push(numbers(b)), () => false);
  pacer.add(batch(1));
  pacer.add(batch(2));
  pacer.flush();
  mock.timers.tick(PUBLISH_MS * 2);
  assert.deepEqual(published, [[1], [2]]);
});

test('joined batches sum the skipped and take no message twice', () => {
  const joined = joinBatches(joinBatches(undefined, { ...batch(1, 2), dropped: 3 }),
    { ...batch(1, 2, 3), dropped: 4, per_second: 9 });
  assert.deepEqual(numbers(joined), [1, 2, 3]);
  assert.equal(joined.dropped, 7);
  assert.equal(joined.per_second, 9);
  assert.equal(joinBatches(joined, { messages: undefined }).state, 'ok');
});

test('the slide counts matching messages above the one that was newest', () => {
  const old = [message(2, { kind: 'a' }), message(1, { kind: 'b' })];
  const next = [message(4, { kind: 'b' }), message(3, { kind: 'a' }), ...old];
  assert.equal(addedAbove(next, old, { kind: '' }), 2);
  assert.equal(addedAbove(next, old, { kind: 'a' }), 1);
  assert.equal(addedAbove(next, [], { kind: '' }), 0, 'the first load does not slide');
  assert.equal(addedAbove([message(9, { kind: 'a' })], old, { kind: '' }), 1);
});
