// In <script setup> a top-level name hides a prop of the same name from the template.
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import test from 'node:test';
import { compileScript, parse } from 'vue/compiler-sfc';

const sources = new URL('../src/', import.meta.url);

function declared(statement) {
  if (statement.type === 'ImportDeclaration') {
    return statement.specifiers.map((specifier) => specifier.local.name);
  }
  if (statement.type === 'VariableDeclaration') {
    return statement.declarations.map((item) => item.id.name).filter(Boolean);
  }
  return statement.id?.name ? [statement.id.name] : [];
}

const propsCall = (node) => (node?.callee?.name === 'defineProps' ? node : undefined);

test('no component hides a prop from its template', () => {
  const files = readdirSync(sources, { recursive: true }).filter((name) => name.endsWith('.vue'));
  let checked = 0;
  for (const file of files) {
    const { descriptor } = parse(readFileSync(new URL(file, sources), 'utf8'));
    if (!descriptor.scriptSetup) continue;
    const { scriptSetupAst: statements } = compileScript(descriptor, { id: file });
    const call = statements.flatMap((statement) => [
      propsCall(statement.expression),
      ...(statement.declarations ?? []).map((item) => propsCall(item.init)),
    ]).find(Boolean);
    if (!call) continue;
    checked += 1;
    const props = call.arguments[0].properties.map((property) => property.key.name);
    const hidden = statements.flatMap(declared).filter((name) => props.includes(name));
    assert.deepEqual(hidden, [], file);
  }
  assert.ok(checked > 10);
});
