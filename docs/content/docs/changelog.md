---
title: "Changelog"
description: "Release notes and version history for Nuri."
sidebar:
  order: 5
---

Every released version of Nuri and what changed in it. Entries follow [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and version numbers follow [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

The canonical copy lives in [`CHANGELOG.md`](https://github.com/frostybee/nuri/blob/main/CHANGELOG.md) at the repository root. Downloadable archives and release notes are on the [GitHub releases page](https://github.com/frostybee/nuri/releases).

## v1.2.0

Released 2026-12-23. Token output changes for the grammars named under Fixed, where it now matches the reference, so this is a minor release.

### Changed

- **Shiki's fallback colors:** a theme with neither a usable rule without scope nor `editor.foreground` / `editor.background` now defaults to Shiki's fallbacks for its type (`#bbbbbb` on `#1e1e1e` for dark, `#333333` on `#fffffe` for light) instead of `#000000`. This changes plain-text token colors for Aurora X, Horizon, Horizon Bright and Synthwave '84, which now match Shiki.
- **Faster tokenizing and a faster first call:** the regex scanner keeps the last result of each pattern and reuses it along a line, and stops at the first pattern that matches at the search position, as vscode-oniguruma does. Each pattern is also compiled once per engine instance instead of once per rule that uses it. On the benchmark samples, repeated tokenizing takes 30 to 84 percent less time (JavaScript 291 ms to 119 ms, TypeScript 165 ms to 57 ms, Markdown 33 ms to 23 ms, HTML 20 ms to 12 ms, Go 15 ms to 2.4 ms) and the first call for a language 22 to 78 percent less (JavaScript 1.45 s to 0.32 s). Output is unchanged: all fidelity suites pass, and a new test compares tokens with the cache on and off on every fixture sample. `resources/wasm/onig.wasm` is rebuilt from the same Oniguruma 6.9.10 with a changed scanner wrapper.

### Fixed

- **Rules outside a `patterns` list are read as in vscode-textmate:** in a repository entry or an injection, `include` was taken before every other key. vscode-textmate does that only inside a `patterns` list; elsewhere `match`, then `begin`, then a `patterns` key (even an empty list) win over it, and an `include` beside a `repository` is looked up in that repository first. No bundled grammar has such a rule.
- **Popping a rule restores the parent's `\G` anchor:** when a `begin` rule ended, the `\G` anchor was set to where that rule began its content. vscode-textmate restores the anchor that was in force before the rule was pushed, so an `end` pattern like `(?!\G)` in the parent can match right after the child closes. Swift is the visible case: in `class Residence: [Room]`, the `]` was scoped as part of an inherited class.
- **A retokenized capture ends where the capture ends:** a capture with `patterns` was retokenized on the line cut at the capture's end plus a newline. vscode-textmate adds no newline there, so a pattern that looks past the capture sees the end of the text. MATLAB is the visible case: in `case 'alpha'`, the closing quote was scoped as string punctuation, where vscode-textmate keeps it as string content.
- **Captures follow vscode-textmate in four more places:** a capture written as a string (`"1": "name"`) or a number adds no scope, it only starts a token (Racket uses the string form); a capture with `"patterns": []` is retokenized, which hides captures nested inside it; a capture retokenized from the start of the first line can match `\A`; and injections apply inside a retokenized capture.
- **Includes resolve as in vscode-textmate:** a `#name` include was looked up in the repositories around the place the rule is written. vscode-textmate compiles a rule once, the first time a walk from the grammar root reaches it, and looks the name up in the repositories in force on that visit. The two differ in grammars with a nested `repository`. HTML is the visible case: on a tag the grammar does not know (`<foo class="x">`), `class`, `title` and `lang` are now scoped `meta.attribute.unrecognized.*`, as in vscode-textmate. Razor and Wikitext change the same way. New regression fixtures cover nine grammars.
- **Empty rules count as present:** a rule with no usable `match`, no `begin` and no patterns (`{}`, `{"patterns": []}`, `{"match": ""}`) was dropped while parsing, from pattern lists and from the repository. vscode-textmate keeps it as a rule that matches nothing, and a `begin` rule is only removed when all of its patterns are missing. A `begin` rule whose patterns were an empty rule next to a missing include, or one include of an empty repository entry, was therefore removed by mistake. No bundled grammar was affected.
- **Injection selectors match as in vscode-textmate:** a parenthesized group in an injection selector was checked against one scope at a time, ignoring the negations inside it, and a minus sign negated a single scope instead of the whole run of names after it. Selectors are now parsed and matched as vscode-textmate's `matcher.ts` does. Blade and Edge no longer highlight `{{ }}` echoes and directives inside comments and embedded blocks, Jison no longer highlights `$$` inside strings and comments of an action, and Glimmer (`glimmer-js`, `glimmer-ts`) now highlights a `<template>` inside a template literal substitution. An empty selector such as `L:*` now matches every scope, as in vscode-textmate. New tracked regression fixtures cover these cases.
- **Injections are tried in vscode-textmate's order:** a grammar's injections were read into a Go map, so their order changed from run to run, and two injections matching at the same position could give different tokens on different runs. Injections now keep their order from the grammar file and are tried sorted by priority (`L:` first, `R:` last), with the first one tried keeping a tie, as vscode-textmate does. A selector with several comma-separated parts takes the best priority among the parts that match.
- **`injectTo` grammars are applied:** grammars that inject themselves into another grammar, such as the Angular template grammars, Vue directives in Pug and the tagged template grammars for JavaScript and TypeScript, were never applied by `Highlighter`. They are now, and their rules resolve includes against their own repository. Output changes for code those injections reach, for example Angular control flow blocks and inline templates. The matching injections are searched as one scanner whose last result is reused along a line, which keeps the cost to about one extra search per line.
- **`\z` in grammar patterns:** `\z` is rewritten to `$(?!\n)(?<!\n)` as vscode-textmate does, so a rule ending in `\z` no longer closes at every line end (gettext `po`).
- **Rules without usable patterns are skipped:** a begin rule whose child patterns all fall away, through missing includes at any depth, is dropped from the scanner as in vscode-textmate (`jison`).
- **Nested repositories:** a rule defined under a collection with its own `repository` resolves includes against that repository (`objective-c`, `objective-cpp`).
- **Empty `begin` patterns:** `"begin": ""` is a zero width begin rule and no longer dropped (`pug`).
- **Unmatched groups in scope names:** `$2` in a scope name becomes an empty string when group 2 exists but did not match (`razor`).
- **`$base` includes:** `$base` resolves to the grammar tokenization started with, not to the grammar the rule belongs to (`fortran-fixed-form`).
- With these, all 237 tested grammars (474 of 474 grammar and theme pairs) produce output byte-identical to Shiki on the fidelity samples, up from 228.

## v1.1.0

Released 2026-12-07. Token colors change for several bundled themes (see Fixed) and for the grammars and themes that changed upstream (see Changed), so this is a minor release.

### Added

- **Three languages:** `nsis`, `rbs` and `smithy`, from the refreshed upstream grammars, for 260 languages in `bundle/full`.
- **Documentation site:** guides, reference and internals at [frostybee.github.io/nuri](https://frostybee.github.io/nuri/).

### Changed

- **Grammars and themes refreshed:** the bundles now come from `shikijs/textmate-grammars-themes` `8f1828e` (2026-10-08) instead of `022eed00` (2026-05-19). 58 grammars changed, among them C++, CSS, PHP, Rust, Ruby, SQL, Swift, Svelte, Vue and LaTeX, and Typst now uses the Tinymist grammar. 15 themes changed: the four Catppuccin flavours, the three Kanagawa themes, the three Rosé Pine themes, both Solarized themes, Monokai, One Dark Pro and Red.
- **Fidelity fixtures honour `injectTo`:** fixtures are generated with each grammar's `injectTo` list applied, as Shiki does, so cross-grammar injections such as Vue directives in Pug are covered. 228 of 237 tested grammars now produce output byte-identical to Shiki; the core bundle stays at 100%.

### Fixed

- **Theme rules resolve as in vscode-textmate:** a `tokenColors` rule with an empty selector now sets the theme's default foreground and background, taking precedence over `editor.foreground` and `editor.background` (Nord, Min Light and Slack Ochin, among others). Rules with the same selector merge, with the later rule winning. Rules rank by vscode-textmate's specificity, which compares the nearest parent scope names before counting parents, and the `>` child combinator is honoured. Colors that are not hex values are ignored. Every bundled theme now matches vscode-textmate on the fidelity samples, where Nord, Dracula, Catppuccin Mocha and One Dark Pro did not.
- A `theme.Theme` built by hand rather than with `theme.Parse` now compiles its rules on every `Match` call. Use `theme.Parse` for themes that are matched often.

## v1.0.1

Released 2026-06-27.

### Changed

- **The `<pre>` element class is now `nuri`, not `shiki`.** Single-theme output renders `class="nuri <theme-name>"` and multi-theme output renders `class="nuri nuri-themes <theme-names>"`. Stylesheets, transformers, and downstream selectors targeting `.shiki` must be updated to `.nuri`. See [Output Formats](/docs/guides/output-formats).

## v1.0.0

Released 2026-06-24. Initial release.

### Added

- **TextMate grammar engine.** A port of vscode-textmate's tokenizer covering begin/end rules, begin/while rules, captures, end-pattern backreferences, the `\G` anchor, injections, embedded grammars, and `$self` / `$base` / `#repository` includes. See [Shiki Compatibility](/docs/internals/shiki-compatibility).
- **Real Oniguruma, no CGO.** The Oniguruma regex engine is compiled to WebAssembly and run through wazero, a pure Go WASM runtime. This is the same regex binary Shiki uses, so matching behavior is identical down to the edge cases. An opt-in `onig_cgo` build tag swaps in native Oniguruma for higher throughput. See [Architecture](/docs/internals/architecture).
- **Shiki fidelity.** 227 of 234 tested grammars produce output byte-identical to Shiki. The core bundle's 32 fidelity-tested grammars are at 100%. Golden fixtures are generated from a pinned Shiki version and recorded in `provenance.lock.json`. See [Fidelity Testing](/docs/internals/fidelity-testing).
- **Six output formats.** `h.CodeToHTML()`, `h.CodeToANSI()`, `h.CodeToSVG()`, `h.CodeToJSON()`, `h.CodeToPlainText()`, and `h.CodeToTokens()` for raw token access. See [Output Formats](/docs/guides/output-formats).
- **Multi-theme mode.** Tokenize once and resolve colors from several themes in a single pass. The default theme emits inline styles; the rest emit CSS variables, so theme switching is pure CSS. See [Multi-Theme Mode](/docs/guides/multi-theme-mode).
- **Transformer pipeline.** Notation comments (`[!code ++]`, `[!code highlight]`, `[!code focus]`), meta string ranges (`{1,3-5}`), visible whitespace rendering, and custom hooks over the HTML AST through the `Transformer` interface. See [Transformers](/docs/guides/transformers) and [Custom Transformers](/docs/guides/custom-transformers).
- **Line decorations.** Per-line and per-range class, style, and attribute injection via `LineRange`, independent of the notation transformers. See [Line Decorations](/docs/guides/line-decorations).
- **Style-to-class mode.** Deterministic hashed class names in place of inline styles, plus a generated stylesheet shared across every code block on a page. See [Style-to-Class Mode](/docs/guides/style-to-class-mode).
- **WCAG 2.1 contrast correction.** Token foreground colors are adjusted against the theme background to meet a minimum contrast ratio. Configurable with `nuri.WithMinContrast()`; the default ratio is 5.5. See [Contrast Correction](/docs/guides/contrast-correction).
- **Concurrency safety.** WASM instances are held in a bounded LIFO pool sized to `runtime.NumCPU()` by default and adjustable with `nuri.WithPoolSize()`. Highlighting from multiple goroutines is safe. See [Performance and Concurrency](/docs/guides/performance-and-concurrency).
- **Tokenizer safety.** A per-line byte-length pre-filter (`nuri.WithMaxLineLength()`), a per-line soft timeout (`nuri.WithTimeoutMs()`), WASM-level regex interruption, and per-line panic recovery. Each degradation emits the line unstyled and records a `Diagnostic` rather than failing the call. See [Errors and Diagnostics](/docs/reference/errors-and-diagnostics).
- **Language detection.** Resolution by file extension, exact filename, and first-line shebang, plus runtime alias and extension registration. See [Custom Languages and Themes](/docs/guides/custom-languages-and-themes).
- **Two bundles.** `bundle/core` ships 38 popular languages and 65 themes in roughly 0.5 MB; `bundle/full` ships all 257 languages in roughly 1.5 MB. Assets are stored minified and gzipped behind a transparent decompressing filesystem. See [Bundled Languages and Themes](/docs/reference/bundled-languages-and-themes).
- **Custom assets.** Constructors accept any `fs.FS`, so grammars and themes can come from disk, an embedded filesystem, or a test filesystem. `h.LoadLanguage()` and `h.LoadTheme()` register additional assets at runtime. See [Custom Languages and Themes](/docs/guides/custom-languages-and-themes).
- **Standalone theme package.** `theme.Parse()`, `theme.Match()`, and `theme.Store` expose VS Code theme parsing and scope matching independently of the highlighter. See [Theme Package](/docs/reference/theme-package).
- **Compilation cache.** `nuri.WithCompilationCacheDir()` persists the ahead-of-time compiled WASM module across process invocations, removing cold-start cost for short-lived builds. See [Configuration](/docs/reference/configuration).
