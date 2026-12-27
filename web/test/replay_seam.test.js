import { test } from 'node:test';
import assert from 'node:assert/strict';
import { buildTimeline, frameAt, parseChunk } from '../src/replay/engine.js';

// Adjoining answers each carry one neighbor point of the other. Between them the flight was
// written, so that it has an id only in the later one.
const answer = (id, times) => ({
  flights: [{
    id,
    hex: 'abc123',
    flight: 'TEST1',
    emergency: '',
    source: 'receiver',
    first: '1970-01-01T00:16:40Z',
    points: times.map((t) => [t, 10 + t / 1e5, 20, 5000, 0]),
  }],
});

test('a flight that gets its id between two answers is one aircraft', () => {
  const timeline = buildTimeline([
    parseChunk(answer(0, [1000, 1005, 1010, 1015])),
    parseChunk(answer(281, [1010, 1015, 1020, 1025])),
  ]);
  assert.deepEqual(timeline.get('abc123').points.map((p) => p.t), [1000, 1005, 1010, 1015, 1020, 1025]);
  for (let t = 1000; t <= 1025; t += 1) {
    const { aircraft, trails } = frameAt(timeline, t);
    assert.deepEqual(aircraft.map((a) => a.hex), ['abc123'], `at ${t}`);
    assert.equal(trails.size, 1);
  }
});
