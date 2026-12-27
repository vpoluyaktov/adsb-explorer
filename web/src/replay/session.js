// The state of one replay: its range, the time played, and the stretches of points loaded
// around it. No DOM and no timers: advance() is told how much time has passed.
import { TRAIL_MAX_AGE_S } from '../lib.js';
import {
  buildTimeline, frameAt, parseChunk, quietUntil,
} from './engine.js';

export const SPEEDS = [1, 5, 20, 60, 300];
export const INITIAL_SPEED = 20;
export const STEP_S = 60;
// Ranges are asked for by the hour, so that the browser can keep them.
export const BLOCK_S = 3600;
// How long before it is played the next stretch is asked for.
const AHEAD_WALL_S = 15;
const AHEAD_MIN_S = 120;

export const parseSpeed = (value) => (SPEEDS.includes(Number(value)) ? Number(value) : INITIAL_SPEED);

const blockOf = (t) => Math.floor(t / BLOCK_S) * BLOCK_S;

// from and to in Unix seconds. load(from, to, signal) resolves to the answer of /api/replay.
// activity, if known, is the answer of /api/replay/activity for the range. changed() is called
// when something arrived or failed.
export function createSession({
  from, to, load, activity, speed = INITIAL_SPEED, skipQuiet = true, changed = () => {},
}) {
  const state = {
    from, to, t: from, playing: true, speed, skipQuiet, error: '', skipped: undefined,
  };
  const loaded = new Map();
  const loading = new Map();
  let timeline = new Map();
  let builtFor = '';

  // The block that holds the time; the end of the range belongs to the last one.
  const current = () => blockOf(Math.min(state.t, state.to - 1));

  // No request where the activity shows that no flight was received.
  function quiet(start, end) {
    if (!activity?.counts) return false;
    const origin = Date.parse(activity.from) / 1000;
    const first = Math.floor((start - origin) / activity.step);
    const last = Math.ceil((end - origin) / activity.step);
    if (first < 0 || last > activity.counts.length) return false;
    return activity.counts.slice(first, last).every((count) => count === 0);
  }

  // The starts of the blocks needed now: back as far as trails reach, and ahead.
  function wanted() {
    const ahead = Math.max(AHEAD_MIN_S, state.speed * AHEAD_WALL_S);
    const starts = [];
    const last = blockOf(Math.min(state.t + ahead, state.to - 1));
    for (let start = blockOf(Math.max(state.from, state.t - TRAIL_MAX_AGE_S)); start <= last;
      start += BLOCK_S) starts.push(start);
    return starts;
  }

  async function request(start) {
    const [a, b] = [Math.max(start, state.from), Math.min(start + BLOCK_S, state.to)];
    if (quiet(a, b)) {
      loaded.set(start, []);
      return;
    }
    const controller = new AbortController();
    loading.set(start, controller);
    try {
      const body = await load(a, b, controller.signal);
      if (controller.signal.aborted) return;
      loaded.set(start, parseChunk(body));
    } catch (err) {
      if (controller.signal.aborted) return;
      console.warn('loading the replay failed:', err);
      state.error = err.message;
    }
    loading.delete(start);
    changed();
  }

  function cancel(keep = new Set()) {
    for (const [start, controller] of loading) {
      if (keep.has(start)) continue;
      controller.abort();
      loading.delete(start);
    }
  }

  // Asks for what is missing and drops what is no longer needed. After a failure nothing is
  // asked for until retry().
  function ensure() {
    const need = new Set(wanted());
    cancel(need);
    for (const start of loaded.keys()) if (!need.has(start)) loaded.delete(start);
    if (state.error) return;
    for (const start of need) if (!loaded.has(start) && !loading.has(start)) request(start);
  }

  // Whether everything up to the time is there.
  function ready() {
    const now = current();
    return wanted().filter((start) => start <= now).every((start) => loaded.has(start));
  }

  // The adjoining blocks around the time, so that no hole is bridged.
  function present() {
    const now = current();
    const starts = [];
    for (let start = now; loaded.has(start); start -= BLOCK_S) starts.unshift(start);
    for (let start = now + BLOCK_S; loaded.has(start); start += BLOCK_S) starts.push(start);
    return starts;
  }

  function frame() {
    if (!ready()) return undefined;
    const starts = present();
    const key = starts.join();
    if (key !== builtFor) {
      builtFor = key;
      timeline = buildTimeline(starts.map((start) => loaded.get(start)));
    }
    return frameAt(timeline, state.t);
  }

  function skip() {
    if (!frame()) return;
    const next = quietUntil(timeline, state.t, state.from);
    if (next === undefined) return;
    const starts = present();
    const covered = Math.min(state.to, starts[starts.length - 1] + BLOCK_S);
    const target = Math.min(next, covered);
    if (target <= state.t) return;
    // One notice for a quiet time that takes several stretches to cross.
    state.skipped = { from: state.skipped?.open ? state.skipped.from : state.t, to: target, open: target < next };
    state.t = target;
  }

  // Plays wallSeconds further. Stands still while a stretch is missing.
  function advance(wallSeconds) {
    if (!state.playing || !ready()) return;
    const starts = present();
    const covered = starts[starts.length - 1] + BLOCK_S;
    state.t = Math.min(state.t + wallSeconds * state.speed, covered, state.to);
    if (state.skipQuiet) skip();
    if (state.t >= state.to) state.playing = false;
  }

  function seek(t) {
    state.t = Math.max(state.from, Math.min(state.to, t));
    state.skipped = undefined;
    state.error = '';
    cancel(new Set(wanted()));
  }

  return {
    state,
    ensure,
    advance,
    seek,
    frame,
    ready,
    step: (direction) => seek(state.t + direction * STEP_S),
    play() {
      if (state.t >= state.to) seek(state.from);
      state.playing = true;
    },
    pause() { state.playing = false; },
    retry() {
      state.error = '';
      ensure();
    },
    stop() {
      cancel();
      loaded.clear();
    },
  };
}
