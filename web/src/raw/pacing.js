// Timing of the raw screen: when to show what arrived, when to admit that the connection is
// lost, and how long to wait before trying again. No DOM access.
import { MAX_MESSAGES } from './buffer.js';

export const PUBLISH_MS = 1000;
export const GRACE_MS = 3000;
export const STEADY_MS = 10000;
export const MIN_RETRY_MS = 1000;
export const MAX_RETRY_MS = 30000;

// upMs is how long the lost connection had been delivering, 0 if it never did. A connection
// that drops soon after its first batch keeps backing off.
export function backoff(retryMs, upMs) {
  const delay = upMs >= STEADY_MS ? MIN_RETRY_MS : retryMs;
  return { delay, next: Math.min(delay * 2, MAX_RETRY_MS) };
}

// Calls expire once a loss has lasted GRACE_MS without a recovery in between.
export function createGrace(expire) {
  let timer;
  const recover = () => {
    clearTimeout(timer);
    timer = undefined;
  };
  const lose = () => {
    timer ??= setTimeout(expire, GRACE_MS);
  };
  return { lose, recover };
}

// Joins two batches. Messages are oldest first; those a reconnect sends again are left out.
export function joinBatches(pending, batch) {
  const messages = pending?.messages ?? [];
  const last = messages.at(-1);
  const added = (batch.messages ?? []).filter((m) => !last || m.n > last.n || m.t > last.t);
  return {
    ...pending,
    ...batch,
    dropped: (pending?.dropped ?? 0) + (batch.dropped ?? 0),
    messages: messages.concat(added).slice(-MAX_MESSAGES),
  };
}

// Publishes what arrives at most once every PUBLISH_MS; the first messages at once.
export function createPacer(publish, isEmpty, now = Date.now) {
  let pending;
  let timer;
  let shownAt = -Infinity;
  const flush = () => {
    clearTimeout(timer);
    timer = undefined;
    if (!pending) return;
    const batch = pending;
    pending = undefined;
    shownAt = now();
    publish(batch);
  };
  const add = (batch, atOnce = false) => {
    pending = joinBatches(pending, batch);
    const wait = shownAt + PUBLISH_MS - now();
    if (atOnce || wait <= 0 || (isEmpty() && pending.messages.length)) flush();
    else timer ??= setTimeout(flush, wait);
  };
  return { add, flush };
}

// Applies the newest value offered, at most once every ms. now applies at once, and after
// "nothing" the next value is applied at once too.
export function createThrottle(apply, ms = PUBLISH_MS, clock = Date.now) {
  let timer;
  let next;
  let at = -Infinity;
  const cancel = () => {
    clearTimeout(timer);
    timer = undefined;
  };
  const now = (value) => {
    cancel();
    at = value === undefined ? -Infinity : clock();
    apply(value);
  };
  const offer = (value) => {
    next = value;
    if (timer) return;
    const wait = at + ms - clock();
    if (wait <= 0) now(value);
    else timer = setTimeout(() => now(next), wait);
  };
  return { offer, now, cancel };
}
