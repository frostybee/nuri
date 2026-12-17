// Shared utilities for vscode-textmate-based fixture generation.
// Modeled after giallo's scripts/lib/textmate-common.js.

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { createRequire } from 'node:module';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const require = createRequire(import.meta.url);

const vsctmRoot = path.resolve(__dirname, '..', '..', '..', 'vscode-textmate');
const { Registry, parseRawGrammar } = require(path.join(vsctmRoot, 'out', 'src', 'main'));
const { EncodedTokenAttributes } = require(path.join(vsctmRoot, 'out', 'src', 'encodedTokenAttributes'));

const grammarsThemesRoot = path.resolve(__dirname, '..', '..', '..', 'grammars-themes');
const GRAMMAR_DIR = path.join(grammarsThemesRoot, 'packages', 'tm-grammars', 'grammars');
const THEMES_DIR = path.join(grammarsThemesRoot, 'packages', 'tm-themes', 'themes');

export { Registry, parseRawGrammar };

export async function getOniguruma() {
  const vscodeOniguruma = require(path.join(vsctmRoot, 'node_modules', 'vscode-oniguruma'));
  const wasmBin = fs.readFileSync(
    path.join(vsctmRoot, 'node_modules', 'vscode-oniguruma', 'release', 'onig.wasm')
  ).buffer;
  await vscodeOniguruma.loadWASM(wasmBin);
  return {
    createOnigScanner(patterns) { return new vscodeOniguruma.OnigScanner(patterns); },
    createOnigString(s) { return new vscodeOniguruma.OnigString(s); },
  };
}

/**
 * @param {{ injections?: boolean }} [options]
 *   `injections`: honour each grammar's `injectTo` list, as VS Code does through its
 *   extension manifest and Shiki does through the grammar JSON. vscode-textmate itself
 *   ignores the key; it only sees injections through the registry's `getInjections`
 *   callback. Injectors for a scope are listed in grammar file name order.
 */
export async function createRegistry(options = {}) {
  const { injections = false } = options;
  const loadedGrammars = new Map();
  const nameToScope = new Map();
  const injectorsByTarget = new Map();

  const files = fs.readdirSync(GRAMMAR_DIR).sort();
  for (const file of files) {
    const ext = path.extname(file).toLowerCase();
    if (ext !== '.json') continue;
    const baseName = path.basename(file, ext).toLowerCase();
    const fullPath = path.join(GRAMMAR_DIR, file);
    try {
      const content = fs.readFileSync(fullPath, 'utf-8');
      const rawGrammar = parseRawGrammar(content, fullPath);
      if (rawGrammar && rawGrammar.scopeName) {
        loadedGrammars.set(rawGrammar.scopeName, rawGrammar);
        nameToScope.set(baseName, rawGrammar.scopeName);
        const injectTo = JSON.parse(content).injectTo;
        if (Array.isArray(injectTo)) {
          for (const target of injectTo) {
            if (!injectorsByTarget.has(target)) injectorsByTarget.set(target, []);
            injectorsByTarget.get(target).push(rawGrammar.scopeName);
          }
        }
      }
    } catch (err) {
      console.warn(`  WARN: failed to parse grammar ${baseName}: ${err.message}`);
    }
  }

  const onigLib = await getOniguruma();
  const registry = new Registry({
    onigLib,
    loadGrammar: async (scopeName) => loadedGrammars.get(scopeName) || null,
    getInjections: injections
      ? (scopeName) => injectorsByTarget.get(scopeName)
      : undefined,
  });

  for (const [scopeName] of loadedGrammars) {
    try {
      await registry.loadGrammar(scopeName);
    } catch (err) {
      console.warn(`  WARN: failed to load grammar ${scopeName}: ${err.message}`);
    }
  }

  return { registry, nameToScope, EncodedTokenAttributes };
}

// Shiki's fallback editor colors (VSCODE_FALLBACK_EDITOR_FG / _BG in @shikijs/primitive).
const FALLBACK_FG = { light: '#333333', dark: '#bbbbbb' };
const FALLBACK_BG = { light: '#fffffe', dark: '#1e1e1e' };

/**
 * Loads a theme the way Shiki's normalizeTheme hands it to vscode-textmate: the default
 * foreground and background come from the first rule without name or scope, then from
 * editor.foreground / editor.background, then from Shiki's fallbacks for the theme type,
 * and a rule carrying them is prepended unless the first rule already has no scope.
 */
export function loadTheme(themeName) {
  const themePath = path.join(THEMES_DIR, themeName + '.json');
  const raw = JSON.parse(fs.readFileSync(themePath, 'utf-8'));
  const settings = [...(raw.settings || raw.tokenColors || [])];
  const type = raw.type || 'dark';

  let { fg, bg } = raw;
  if (!bg || !fg) {
    const globalSetting = settings.find((s) => !s.name && !s.scope);
    if (globalSetting?.settings?.foreground) fg = globalSetting.settings.foreground;
    if (globalSetting?.settings?.background) bg = globalSetting.settings.background;
    if (!fg && raw.colors?.['editor.foreground']) fg = raw.colors['editor.foreground'];
    if (!bg && raw.colors?.['editor.background']) bg = raw.colors['editor.background'];
    if (!fg) fg = type === 'light' ? FALLBACK_FG.light : FALLBACK_FG.dark;
    if (!bg) bg = type === 'light' ? FALLBACK_BG.light : FALLBACK_BG.dark;
  }
  if (!(settings[0] && settings[0].settings && !settings[0].scope)) {
    settings.unshift({ settings: { foreground: fg, background: bg } });
  }
  return { name: raw.name || themeName, settings, colors: raw.colors };
}

export function getVsctmVersion() {
  const pkg = JSON.parse(fs.readFileSync(path.join(vsctmRoot, 'package.json'), 'utf-8'));
  return pkg.version;
}
