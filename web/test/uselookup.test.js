// fetch is stubbed; nothing reaches the network. Needs node_modules (npm ci).
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { setImmediate as settle } from 'node:timers/promises';
import { effectScope, reactive } from 'vue';

import { useLookup } from '../src/composables/useLookup.js';

function start(t, item) {
  const requests = [];
  t.mock.method(globalThis, 'fetch', (url) => new Promise((resolve) => {
    requests.push({
      url,
      answer: (registration, route = 'unknown') => resolve({
        ok: true,
        json: async () => ({ aircraft: { status: 'ok', registration }, route: { status: route } }),
      }),
      fail: () => resolve({ ok: false, status: 500 }),
    });
  }));
  t.mock.method(console, 'warn', () => {});
  const current = reactive({ ...item });
  const scope = effectScope();
  const state = scope.run(() => useLookup(() => current));
  t.after(() => scope.stop());
  return { requests, current, scope, state };
}

test('a late answer for the previous aircraft is ignored', async (t) => {
  const { requests, current, state } = start(t, { hex: 'aaaaaa' });
  current.hex = 'bbbbbb';
  await settle();
  requests[1].answer('SECOND');
  await settle();
  requests[0].answer('FIRST');
  await settle();
  assert.equal(state.aircraft.registration, 'SECOND');
});

test('selecting another aircraft clears the old details at once', async (t) => {
  const { requests, current, state } = start(t, { hex: 'aaaaaa' });
  requests[0].answer('FIRST');
  await settle();
  current.hex = 'bbbbbb';
  await settle();
  assert.equal(state.aircraft, undefined);
  assert.equal(state.loading, true);
});

test('a new callsign reloads; a missing one keeps the route', async (t) => {
  const { requests, current, state } = start(t, { hex: 'aaaaaa' });
  requests[0].answer('N1');
  await settle();
  current.flight = 'TEST123';
  await settle();
  assert.equal(requests[1].url, 'api/lookup/aaaaaa?callsign=TEST123');
  requests[1].answer('N1', 'ok');
  await settle();
  current.flight = undefined;
  await settle();
  assert.equal(requests.length, 2);
  assert.equal(state.route.status, 'ok');

  // A failed refresh keeps what is already shown.
  current.flight = 'TEST456';
  await settle();
  requests[2].fail();
  await settle();
  assert.equal(state.aircraft.registration, 'N1');
  assert.equal(state.route.status, 'unavailable');
});

test('non-ICAO addresses are not looked up', async (t) => {
  const { requests, state } = start(t, { hex: '~aaaaa' });
  await settle();
  assert.equal(requests.length, 0);
  assert.equal(state.supported, false);
  assert.equal(state.loading, false);
});

test('answers after the details close are dropped', async (t) => {
  const { requests, scope, state } = start(t, { hex: 'aaaaaa' });
  scope.stop();
  requests[0].answer('LATE');
  await settle();
  assert.equal(state.aircraft, undefined);
});
