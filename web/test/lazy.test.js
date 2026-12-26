import assert from 'node:assert/strict';
import test from 'node:test';
import {
  hasTypedText, loadPart, reloadDecision, takeResume,
} from '../src/lazy.js';

// A page whose storage lives through its reloads.
function page({ online = true, fields = [], storage = true } = {}) {
  const items = new Map();
  const env = {
    reloads: 0,
    online: () => online,
    fields: () => fields,
    get: (key) => items.get(key),
    set: (key, value) => storage && Boolean(items.set(key, value)),
    remove: (key) => items.delete(key),
    reload: () => { env.reloads += 1; },
  };
  return env;
}
const gone = () => Promise.reject(new TypeError('Failed to fetch dynamically imported module'));
const there = () => Promise.resolve('module');
// Lets a load that reloads get as far as it goes; its promise never settles.
const settle = () => new Promise((resolve) => { setTimeout(resolve, 0); });

test('a reload is made only online, not yet made, and with nothing typed', () => {
  const base = { online: true, reloaded: false, typed: false };
  assert.equal(reloadDecision(base), 'reload');
  for (const change of [{ online: false }, { reloaded: true }, { typed: true }]) {
    assert.equal(reloadDecision({ ...base, ...change }), 'message');
  }
});

test('a part that is gone reloads the page once and then fails', async () => {
  const env = page();
  loadPart('raw', gone, env);
  await settle();
  assert.equal(env.reloads, 1);
  await assert.rejects(loadPart('raw', gone, env), TypeError);
  await assert.rejects(loadPart('radar', gone, env), TypeError);
  assert.equal(env.reloads, 1);
});

test('once the part has loaded, a later release reloads again', async () => {
  const env = page();
  loadPart('raw', gone, env);
  await settle();
  assert.equal(await loadPart('radar', there, env), 'module');
  await assert.rejects(loadPart('3d', gone, env));
  assert.equal(await loadPart('raw', there, env), 'module');
  loadPart('3d', gone, env);
  await settle();
  assert.equal(env.reloads, 2);
});

test('nothing is reloaded offline, over typed text, or without storage', async () => {
  const typed = [{ type: 'password', value: 'abc', defaultValue: '' }];
  for (const env of [page({ online: false }), page({ fields: typed }), page({ storage: false })]) {
    await assert.rejects(loadPart('raw', gone, env));
    assert.equal(env.reloads, 0);
  }
});

test('only the users screen is opened again, and once', async () => {
  const env = page();
  loadPart('users', gone, env);
  await settle();
  assert.equal(takeResume(env), 'users');
  assert.equal(takeResume(env), '');
  const other = page();
  loadPart('raw', gone, other);
  await settle();
  assert.equal(takeResume(other), '');
});

test('typed text is what differs from where a field started', () => {
  const field = (type, value, more) => ({
    type, value, defaultValue: '', ...more,
  });
  assert.ok(hasTypedText([field('text', 'a')]));
  assert.ok(hasTypedText([field('textarea', 'a')]));
  assert.ok(!hasTypedText([field('text', ''), field('checkbox', 'on'), field('number', '5'),
    field('text', 'a', { readOnly: true }), field('text', 'a', { defaultValue: 'a' })]));
});
