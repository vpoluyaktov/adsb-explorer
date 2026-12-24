import assert from 'node:assert/strict';
import { test } from 'node:test';
import {
  copyText, errorMessage, isAdmin, normalizeUsername, passwordProblem, sessionEvent, sessionsText,
  roleNeedsConfirm, userActions, USERNAME_PATTERN, userStatus, waitText,
} from '../src/account.js';
import { fetchMe, onSession } from '../src/api.js';
import { decoderNotice } from '../src/decoder.js';

const answer = (status, body) => ({
  status, ok: status < 300, json: async () => body, clone() { return this; },
});

test('usernames are trimmed, lowercased and checked', () => {
  assert.equal(normalizeUsername('  Anna '), 'anna');
  for (const good of ['ab', 'a.b_c-9', `a${'b'.repeat(31)}`]) assert.ok(USERNAME_PATTERN.test(good), good);
  for (const bad of ['a', '.ab', 'Anna', 'a b', `a${'b'.repeat(32)}`]) assert.ok(!USERNAME_PATTERN.test(bad), bad);
});

test('every error of the contract has plain words', () => {
  const errors = ['password too short', 'password too long', 'password unchanged',
    'password is the username', 'wrong password', 'password change required', 'forbidden',
    'invalid username', 'invalid role', 'username taken', 'too many users',
    'not on your own account', 'no such user', 'invalid request'];
  for (const error of errors) assert.doesNotMatch(errorMessage(400, error), /HTTP/, error);
  assert.match(errorMessage(500, 'boom'), /HTTP 500/);
  assert.equal(errorMessage(429, '', '5'), 'Too many attempts. Try again in 5 seconds.');
  assert.equal(errorMessage(429, '', '900'), 'Too many attempts. Try again in 15 minutes.');
  assert.equal(waitText(Number(null)), 'later');
});

test('a new password is checked before it is sent', () => {
  const check = (next, extra) => passwordProblem({ current: 'old-password', next, repeat: next, ...extra }, 'annasmith1');
  assert.equal(check('long enough 1'), '');
  assert.match(check('short'), /at least 10/);
  assert.match(check('é'.repeat(37)), /too long/);
  assert.match(check('old-password'), /differ/);
  assert.match(check('annasmith1'), /username/);
  assert.match(check('long enough 1', { repeat: 'long enough 2' }), /not the same/);
});

test('the owner of the screen gets only their password', () => {
  const me = { username: 'admin', role: 'admin' };
  assert.deepEqual(userActions({ username: 'admin' }, me), ['own-password']);
  assert.deepEqual(userActions({ username: 'anna', disabled: false }, me),
    ['role', 'disable', 'new-password', 'delete']);
  assert.ok(userActions({ username: 'anna', disabled: true }, me).includes('enable'));
  assert.equal(userStatus({ disabled: true, must_change_password: true }), 'Disabled');
  assert.equal(userStatus({ must_change_password: true }), 'Has to set a password');
  assert.equal(userStatus({}), 'Active');
  assert.equal(sessionsText(0), 'Not signed in');
  assert.equal(sessionsText(2), 'Signed in on 2 devices');
  assert.ok(isAdmin(me) && !isAdmin({ role: 'viewer' }) && !isAdmin(undefined));
});

test('only making an admin asks first', () => {
  assert.ok(roleNeedsConfirm('admin'));
  assert.ok(!roleNeedsConfirm('viewer'));
});

test('viewers are not told to press a button', () => {
  const stopped = { ok: false, state: 'stopped' };
  assert.equal(decoderNotice(stopped, false).text, 'The receiver is paused by the owner');
  assert.match(decoderNotice(stopped).text, /dongle is free/);
});

test('responses tell when the session ended or needs a password', async () => {
  assert.deepEqual(await sessionEvent(answer(401)), { type: 'signed-out' });
  assert.deepEqual(await sessionEvent(answer(403, { error: 'password change required' })), { type: 'password' });
  assert.equal(await sessionEvent(answer(403, { error: 'wrong password' })), undefined);
  assert.equal(await sessionEvent(answer(200, {})), undefined);
});

test('asking who is signed in reports it', async () => {
  const events = [];
  onSession((event) => events.push(event));
  const me = { username: 'anna', role: 'viewer', must_change_password: true };
  globalThis.fetch = async () => answer(200, me);
  await fetchMe();
  assert.deepEqual(events, [{ type: 'me', me }]);
  onSession(() => {});
});

test('copying falls back when there is no clipboard', async () => {
  let written;
  assert.ok(await copyText('s', { clipboard: { writeText: async (t) => { written = t; } }, fallback: () => false }));
  assert.equal(written, 's');
  assert.ok(await copyText('s', { clipboard: undefined, fallback: () => true }));
  const refusing = { writeText: async () => { throw new Error('denied'); } };
  assert.equal(await copyText('s', { clipboard: refusing, fallback: () => false }), false);
});
