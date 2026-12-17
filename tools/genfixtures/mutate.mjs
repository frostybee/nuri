#!/usr/bin/env node

// Sample mutator for the mutation fidelity run. For every grammar in a config it
// writes variants of the upstream sample that reach rules and states the sample
// does not: lines removed or moved, delimiters dropped or doubled, and words taken
// from the grammar's own patterns inserted. The same seed writes the same files.
//
// Usage: node mutate.mjs [--config matrix.mutations.config.json] [--seed 1] [--variants 5]

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));

function arg(name, fallback) {
  const i = process.argv.indexOf(`--${name}`);
  return i >= 0 ? process.argv[i + 1] : fallback;
}

const configPath = arg('config', 'matrix.mutations.config.json');
const seed = Number(arg('seed', '1'));
const variants = Number(arg('variants', '5'));
const config = JSON.parse(fs.readFileSync(configPath, 'utf-8'));
const sourceSamples = path.resolve(here, '..', '..', 'grammars-themes', 'samples');
const grammarDir = path.resolve(here, '..', '..', 'grammars-themes', 'packages', 'tm-grammars', 'grammars');

const MAX_LINES = 80;
const MAX_WORDS = 400;
const DELIMITERS = ['(', ')', '{', '}', '[', ']', '<', '>', '"', "'", '`', '-', '/', '*', '#'];

// ── Deterministic random numbers ─────────────────────────────────────

function hashString(text) {
  let h = 2166136261;
  for (let i = 0; i < text.length; i++) {
    h ^= text.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return h >>> 0;
}

function random(seedValue) {
  let a = seedValue >>> 0;
  const next = () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
  return {
    int: (n) => Math.floor(next() * n),
    pick: (list) => list[Math.floor(next() * list.length)],
  };
}

// ── Dictionary: literal text found in the grammar's patterns ─────────

/**
 * Returns the runs of literal characters in a regular expression source, for
 * example `isset` and `unset` from `\b(isset|unset)\b` and `<%--` from `<%--`.
 * It is a rough reading: anything that is not plainly a literal ends the run.
 */
export function literalRuns(source) {
  const runs = [];
  let run = '';
  const flush = () => {
    if (run.length >= 2) runs.push(run);
    run = '';
  };
  const chars = Array.from(source);
  for (let i = 0; i < chars.length; i++) {
    const c = chars[i];
    if (c === '\\') {
      const next = chars[i + 1];
      i++;
      if (next !== undefined && !/[A-Za-z0-9]/.test(next)) run += next;
      else flush();
    } else if (c === '[') {
      flush();
      let depth = 1;
      for (i++; i < chars.length && depth > 0; i++) {
        if (chars[i] === '\\') i++;
        else if (chars[i] === '[') depth++;
        else if (chars[i] === ']') depth--;
      }
      i--;
    } else if (c === '(') {
      flush();
      if (chars[i + 1] === '?') {
        // Skip the group prefix: (?:  (?=  (?!  (?<=  (?<!  (?<name>  (?i)  (?i:
        let j = i + 2;
        if (chars[j] === '<' && chars[j + 1] !== '=' && chars[j + 1] !== '!') {
          while (j < chars.length && chars[j] !== '>') j++;
        } else {
          while (j < chars.length && /[<=!:a-zA-Z-]/.test(chars[j]) && chars[j - 1] !== ':' && chars[j - 1] !== '=' && chars[j - 1] !== '!') j++;
          j--;
        }
        i = j;
        if (chars[i + 1] === ')') i++;
      }
    } else if (c === '*' || c === '?' || c === '{') {
      // The character before a quantifier is optional or repeated, not a literal.
      run = run.slice(0, -1);
      flush();
      if (c === '{') while (i < chars.length && chars[i] !== '}') i++;
    } else if (c === '+') {
      flush();
    } else if (c === ')' || c === '|' || c === '.' || c === '^' || c === '$') {
      flush();
    } else if (/\s/.test(c)) {
      flush();
    } else {
      run += c;
    }
  }
  flush();
  return runs;
}

function dictionary(grammarJson) {
  const words = new Set();
  const walk = (node) => {
    if (Array.isArray(node)) return node.forEach(walk);
    if (!node || typeof node !== 'object') return;
    for (const key of ['match', 'begin', 'end', 'while']) {
      if (typeof node[key] === 'string') literalRuns(node[key]).forEach((w) => words.add(w));
    }
    Object.values(node).forEach(walk);
  };
  walk(grammarJson);
  return [...words].sort().slice(0, MAX_WORDS);
}

const MAX_PAIRS = 2000;

/**
 * Returns pairs of literal text: one from a rule's `begin` pattern and one from a
 * pattern that applies inside that rule. Written one after the other they open the
 * rule and then reach its child, which a word placed at random rarely does.
 */
function nestedPairs(grammarJson) {
  const repository = grammarJson.repository || {};
  const pairs = new Map();
  // The literals a child pattern can match, following local includes two levels.
  const childLiterals = (child, depth) => {
    if (!child || typeof child !== 'object') return [];
    if (typeof child.include === 'string') {
      const target = child.include.startsWith('#') ? repository[child.include.slice(1)] : null;
      return target && depth > 0 ? childLiterals(target, depth - 1) : [];
    }
    const own = [];
    for (const key of ['match', 'begin']) {
      if (typeof child[key] === 'string') own.push(...literalRuns(child[key]));
    }
    if (own.length === 0 && Array.isArray(child.patterns) && depth > 0) {
      for (const inner of child.patterns) own.push(...childLiterals(inner, depth - 1));
    }
    return own;
  };
  const walk = (node) => {
    if (Array.isArray(node)) return node.forEach(walk);
    if (!node || typeof node !== 'object') return;
    if (typeof node.begin === 'string' && Array.isArray(node.patterns)) {
      const opens = literalRuns(node.begin);
      for (const child of node.patterns) {
        for (const inner of childLiterals(child, 2)) {
          for (const open of opens) pairs.set(`${open}\u0000${inner}`, [open, inner]);
        }
      }
    }
    Object.values(node).forEach(walk);
  };
  walk(grammarJson);
  return [...pairs.keys()].sort().slice(0, MAX_PAIRS).map((key) => pairs.get(key));
}

// ── Mutations ────────────────────────────────────────────────────────

function mutate(lines, words, pairs, rng) {
  const out = lines.slice();
  const count = 6 + rng.int(10);
  for (let n = 0; n < count && out.length > 0; n++) {
    const at = rng.int(out.length);
    const chars = Array.from(out[at]);
    const kinds = words.length === 0 ? 5 : pairs.length === 0 ? 8 : 11;
    switch (rng.int(kinds)) {
      case 0:
        out.splice(at, 1);
        break;
      case 1: {
        const [moved] = out.splice(at, 1);
        out.splice(rng.int(out.length + 1), 0, moved);
        break;
      }
      case 2:
        out[at] = chars.slice(0, rng.int(chars.length + 1)).join('');
        break;
      case 3: {
        const spots = chars.map((c, i) => (DELIMITERS.includes(c) ? i : -1)).filter((i) => i >= 0);
        if (spots.length > 0) {
          chars.splice(rng.pick(spots), 1);
          out[at] = chars.join('');
        }
        break;
      }
      case 4: {
        const spots = chars.map((c, i) => (DELIMITERS.includes(c) ? i : -1)).filter((i) => i >= 0);
        if (spots.length > 0) {
          const spot = rng.pick(spots);
          chars.splice(spot, 0, chars[spot]);
        } else {
          chars.splice(rng.int(chars.length + 1), 0, rng.pick(DELIMITERS));
        }
        out[at] = chars.join('');
        break;
      }
      case 8:
      case 9:
      case 10: {
        // Open a rule and reach one of its children: on a line of its own, or in
        // front of an existing line.
        const [open, inner] = rng.pick(pairs);
        const text = open + rng.pick(['', ' ']) + inner + rng.pick(['', ' ']);
        if (rng.int(2) === 0) out.splice(at, 0, text);
        else out[at] = text + out[at];
        break;
      }
      default: {
        // Insert a word from the grammar's patterns: at the line start, at the
        // end, after a space, or anywhere.
        const word = rng.pick(words);
        const spaces = chars.map((c, i) => (c === ' ' ? i + 1 : -1)).filter((i) => i >= 0);
        const where = [0, chars.length, spaces.length > 0 ? rng.pick(spaces) : 0, rng.int(chars.length + 1)];
        const pad = rng.pick(['', ' ', ' ']);
        chars.splice(rng.pick(where), 0, ...Array.from(word + pad));
        out[at] = chars.join('');
      }
    }
  }
  return out;
}

// ── Main ─────────────────────────────────────────────────────────────

function main() {
  const outDir = path.resolve(path.dirname(configPath), config.samplesDir);
  fs.rmSync(outDir, { recursive: true, force: true });
  let written = 0;
  for (const grammar of config.grammars) {
    const samplePath = path.join(sourceSamples, `${grammar}.sample`);
    const grammarPath = path.join(grammarDir, `${grammar}.json`);
    if (!fs.existsSync(samplePath) || !fs.existsSync(grammarPath)) {
      console.warn(`  SKIP ${grammar}: no sample or grammar`);
      continue;
    }
    const lines = fs.readFileSync(samplePath, 'utf-8').replace(/\r\n/g, '\n').split('\n');
    const grammarJson = JSON.parse(fs.readFileSync(grammarPath, 'utf-8'));
    const words = dictionary(grammarJson);
    const pairs = nestedPairs(grammarJson);
    const dir = path.join(outDir, grammar);
    fs.mkdirSync(dir, { recursive: true });
    for (let v = 0; v < variants; v++) {
      const rng = random(hashString(`${seed}:${grammar}:${v}`));
      const start = lines.length > MAX_LINES ? rng.int(lines.length - MAX_LINES + 1) : 0;
      const variant = mutate(lines.slice(start, start + MAX_LINES), words, pairs, rng);
      fs.writeFileSync(path.join(dir, `s${seed}-v${v}.sample`), variant.join('\n') + '\n', 'utf-8');
      written++;
    }
  }
  console.log(`Wrote ${written} variants (seed ${seed}) to ${outDir}`);
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main();
}
