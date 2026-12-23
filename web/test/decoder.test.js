import assert from 'node:assert/strict';
import { test } from 'node:test';

import { decoderControl, decoderNotice } from '../src/decoder.js';

test('the button follows the decoder state', () => {
  for (const state of ['running', 'starting']) assert.equal(decoderControl({ state }).action, 'stop');
  for (const state of ['stopped', 'failed']) assert.equal(decoderControl({ state }).action, 'start');
  for (const decoder of [undefined, {}, { state: 'unknown' }, { state: 'other' }]) {
    assert.equal(decoderControl(decoder), undefined);
  }
});

test('stopped is a normal state, not an error', () => {
  for (const ok of [true, false]) {
    assert.deepEqual(decoderNotice({ ok, error: '', state: 'stopped' }),
      { tone: 'info', text: 'Decoder stopped, dongle is free' });
  }
});

test('faults are warnings with the reason', () => {
  assert.equal(decoderNotice(undefined), undefined);
  assert.equal(decoderNotice({ ok: true, state: 'running' }), undefined);
  for (const state of ['running', 'starting', 'failed', 'unknown']) {
    const notice = decoderNotice({ ok: false, error: 'stale', state });
    assert.equal(notice.tone, 'warn', state);
    assert.match(notice.text, /stale/, state);
  }
});
