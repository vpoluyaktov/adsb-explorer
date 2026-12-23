// Runs the polkit rule against a stand-in for polkit's JavaScript API.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';

const source = readFileSync(new URL('../../deploy/adsb-explorer.rules', import.meta.url), 'utf8');
let rule;
new Function('polkit', source)({
  Result: { YES: 'yes', NOT_HANDLED: 'not handled' },
  addRule: (fn) => { rule = fn; },
});

const ask = (user, unit, verb, id = 'org.freedesktop.systemd1.manage-units') => rule(
  { id, lookup: (key) => ({ unit, verb })[key] }, { user },
);

test('the app user may only start and stop the decoder', () => {
  const units = ['adsb-decoder.service', 'adsb-explorer.service', 'ssh.service', undefined];
  const verbs = ['start', 'stop', 'restart', 'reload', 'kill', 'enable', undefined];
  for (const unit of units) {
    for (const verb of verbs) {
      const allowed = unit === 'adsb-decoder.service' && (verb === 'start' || verb === 'stop');
      assert.equal(ask('adsb-explorer', unit, verb), allowed ? 'yes' : 'not handled', `${unit} ${verb}`);
    }
  }
});

test('other users and actions are left to the system defaults', () => {
  assert.equal(ask('nobody', 'adsb-decoder.service', 'stop'), 'not handled');
  assert.equal(ask('adsb-explorer', 'adsb-decoder.service', 'stop', 'org.freedesktop.systemd1.manage-unit-files'),
    'not handled');
});
