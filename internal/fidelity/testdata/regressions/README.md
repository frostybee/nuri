# Regression fixtures

`vscode-textmate` fixtures for inputs the generated matrices do not cover. They are
committed, and `TestGoldenFidelityRegressions` requires every triple to be identical.
Regenerate them from the repository root with:

```bash
go run ./tools/devtool generate -- --config ../../internal/fidelity/testdata/regressions/samples/regressions.config.json
```

`samples/regressions.config.json` runs the GitHub light and dark themes with `injectTo`
honoured. Its samples reach injection selectors that have a negation inside a group: Blade and
Edge comments and embedded blocks, Jison strings and comments in actions, and a Glimmer
`<template>` inside a template literal substitution (`glimmer-js`, `glimmer-ts`).

The other samples each pin one vscode-textmate rule: `angular-ts` and `pug` a grammar injected
through `injectTo` (and, for `pug`, an empty `begin` pattern), `fortran-fixed-form` a `$base`
include reached through another grammar, `objective-c` a rule under a collection with its own
repository, `po` the `\z` anchor, `razor` a scope name that refers to a group that did not
match, `xml` a `begin` rule without `end`, which closes right after `begin` (a `--` inside a
comment and a `<%--`), and `markdown` a `vue` fence whose capture has an empty `patterns`
list.

`samples/repository-binding.config.json`, with its samples under
`samples/repository-binding/`, pins how `#name` includes resolve in grammars with a nested
`repository`: HTML tags the grammar does not know, with attributes it does
(`<foo class="x">`), the same construct through the grammars that enter HTML by key (Vue,
Angular HTML, Razor, Wikitext), HAML for Ruby, the shadowed keys of Objective-C and
Objective-C++, and Crystal. Regenerate it the same way, with its own config path.

`samples/anchors-and-captures.config.json`, with its samples under
`samples/anchors-and-captures/`, pins the `\G` anchor restored when a rule ends (Swift
inheritance clauses), a retokenized capture that ends before the newline (MATLAB `case`
lines), captures written as strings (Racket `|...|` identifiers) and a Razor injection
reached first inside a retokenized capture.
