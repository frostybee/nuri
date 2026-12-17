#!/usr/bin/env node

// Conformance fixture generator: runs real vscode-textmate over its own tokenizer
// test cases (vscode-textmate/test-cases) and writes one self-contained JSON file
// per suite for the Go conformance runner.
//
// Usage: node conformance.mjs

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { Registry, parseRawGrammar, getOniguruma, getVsctmVersion } from './lib/textmate-common.mjs';
import { buildUtf16ToUtf8Map, utf16ToUtf8 } from './lib/offsets.mjs';

const here = path.dirname(fileURLToPath(import.meta.url));
const casesRoot = path.resolve(here, '..', '..', 'vscode-textmate', 'test-cases');
const outputDir = path.resolve(here, '..', '..', 'internal', 'fidelity', 'testdata', 'conformance');

const SUITES = [
  { name: 'first-mate', file: 'first-mate/tests.json' },
  { name: 'suite1', file: 'suite1/tests.json' },
  { name: 'while', file: 'suite1/whileTests.json' },
];

// vscode-textmate reads only the registry's getInjections callback, never a
// grammar's own injectTo list, so the key is dropped from the stored grammars. The
// runners add it back per test from the test's injections.
function storedGrammar(raw) {
  const copy = JSON.parse(JSON.stringify(raw));
  delete copy.injectTo;
  return copy;
}

async function runTest(test, suiteDir, grammars, onigLib) {
  let scopeName = test.grammarScopeName;
  const byScope = new Map();
  const used = [];
  for (const grammarPath of test.grammars) {
    const content = fs.readFileSync(path.join(suiteDir, grammarPath), 'utf-8');
    const raw = parseRawGrammar(content, grammarPath);
    // The registry writes rule ids into the raw grammar, so keep a clean copy first.
    if (!grammars.has(grammarPath)) grammars.set(grammarPath, storedGrammar(raw));
    byScope.set(raw.scopeName, raw);
    used.push(grammarPath);
    if (!scopeName && grammarPath === test.grammarPath) scopeName = raw.scopeName;
  }
  if (!scopeName) throw new Error(`${test.desc}: no grammar for the test`);

  const registry = new Registry({
    onigLib: Promise.resolve(onigLib),
    loadGrammar: async (scope) => byScope.get(scope) || null,
    getInjections: (scope) => (scope === scopeName ? test.grammarInjections : undefined),
  });
  const grammar = await registry.loadGrammar(scopeName);
  if (!grammar) throw new Error(`${test.desc}: grammar ${scopeName} failed to load`);

  const lines = [];
  let ruleStack = null;
  for (const testLine of test.lines) {
    const text = testLine.line;
    const result = grammar.tokenizeLine(text, ruleStack);
    ruleStack = result.ruleStack;

    // The upstream expectations hold a value and scopes per token, without empty
    // tokens on a line that has text. Check them, so a harness mistake cannot pass.
    const actual = result.tokens
      .map((t) => ({ value: text.substring(t.startIndex, t.endIndex), scopes: t.scopes }))
      .filter((t) => text.length === 0 || t.value.length > 0);
    const expected = testLine.tokens.filter((t) => text.length === 0 || t.value.length > 0);
    const shape = (list) => JSON.stringify(list.map((t) => [t.value, t.scopes]));
    if (shape(actual) !== shape(expected)) {
      throw new Error(`${test.desc}: line ${JSON.stringify(text)} differs from the upstream expectation`);
    }

    const map = buildUtf16ToUtf8Map(text);
    const tokens = [];
    for (const t of result.tokens) {
      const end = Math.min(t.endIndex, text.length);
      if (end <= t.startIndex) continue;
      tokens.push({
        start: utf16ToUtf8(map, t.startIndex),
        end: utf16ToUtf8(map, end),
        scopes: t.scopes,
      });
    }
    lines.push({ line: text, tokens });
  }

  return {
    desc: test.desc,
    scopeName,
    grammars: used,
    injections: test.grammarInjections || [],
    lines,
  };
}

async function main() {
  const onigLib = await getOniguruma();
  const vsctmVersion = getVsctmVersion();
  fs.mkdirSync(outputDir, { recursive: true });

  for (const suite of SUITES) {
    const suitePath = path.join(casesRoot, suite.file);
    const suiteDir = path.dirname(suitePath);
    const rawTests = JSON.parse(fs.readFileSync(suitePath, 'utf-8'));
    const grammars = new Map();
    const tests = [];
    for (const test of rawTests) {
      tests.push(await runTest(test, suiteDir, grammars, onigLib));
    }
    const sortedGrammars = {};
    for (const key of [...grammars.keys()].sort()) sortedGrammars[key] = grammars.get(key);

    const outPath = path.join(outputDir, `${suite.name}.json`);
    const out = { vsctmVersion, suite: suite.name, grammars: sortedGrammars, tests };
    fs.writeFileSync(outPath, JSON.stringify(out) + '\n', 'utf-8');
    console.log(`  OK ${suite.name}.json (${tests.length} tests, ${grammars.size} grammars)`);
  }
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
