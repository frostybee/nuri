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
