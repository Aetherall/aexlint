# aexlint

Readability rules for [Oxlint](https://oxc.rs/docs/guide/usage/linter): syntax rules that measure how much a reader must hold at once, and type-aware rules that find knowledge about values repeated, re-checked, or held outside its owner. No autofix.

## Standalone CLI

Requires Node.js 24+.

```sh
pnpx @aetherall/aexlint check
pnpx @aetherall/aexlint check src --typed --format json
```

`check` defaults to the current directory and runs every syntax rule as an error. `--typed` adds every type-aware rule; the project needs its dependencies installed and a TypeScript project (see below). Findings are kept in your user cache directory (`AEXLINT_CACHE_DIR` overrides it): those of syntax rules are reused while the file is unchanged, those of type-aware rules while none of the files its project reads has changed. Other checkouts and worktrees of the same repository share them. `--no-cache` recomputes them all. Default limits:

| Rule                          | Limit                     |
| ----------------------------- | ------------------------- |
| `max-expression-depth`        | 3                         |
| `max-expression-complexity`   | 4                         |
| `max-decision-depth`          | 2                         |
| `max-held-context`            | 3                         |
| `max-call-assembly`           | width 60, 3 outside names |
| `max-interpretation-spread`   | 4                         |
| `max-projection-spread`       | 2                         |
| `no-fact-outside-owner`       | 4                         |
| `no-default-outside-owner`    | 1                         |
| `no-derivation-outside-owner` | 2                         |

The limits are starting points, not validated thresholds. For other limits or a subset of rules, use the plugin.

The CLI runs its own pinned Oxlint and its bundled type-aware backend. It does not use the project's Oxlint, `--type-aware` or `oxlint-tsgolint`, so a project can keep linting with another Oxlint version; the optional `oxlint-tsgolint` peer that package managers list is not needed.

The CLI ignores Oxlint configurations and enables no built-in checks. Oxlint's file exclusions, ignore files and disable comments apply. Add exclusions with repeatable `--ignore-pattern <glob>` or in `.aexlintignore` (one glob per line, `#` comments). `--format`/`-f` accepts Oxlint output formats. Use `--` before paths starting with a dash.

Every rule is an error by default, and any error finding fails the command (exit 1). To change a rule's level, add `.aexlintrc.json` to the current directory, beside `.aexlintignore`:

```json
{ "rules": { "no-else-if": "info", "max-call-assembly": "off" } }
```

Rule names omit the `aexlint/` prefix. `"error"` is the default; `"info"` reports findings without failing the command (exit 0 when only info findings remain); `"off"` does not run the rule. Oxlint shows info findings as warnings: the default format marks them `⚠` (`!` when output is not a terminal) and counts them in `Found 1 warning and 0 errors.`, `unix` ends their lines with `[Warning/aexlint(<rule>)]`, and `json` gives them `"severity": "warning"`. Type-aware rules listed in the file still run only with `--typed`. Unknown rules or levels and malformed JSON fail with exit 2. Limits are not configurable here.

### Adopting gradually with a committed baseline

Record the current findings once and commit the file:

```sh
aexlint check --typed --write-baseline .aexlint-baseline
```

CI then runs `aexlint check --typed --baseline .aexlint-baseline` and reports only findings missing from it. To accept findings, or drop the entries of findings you fixed, record again for the paths you worked on:

```sh
aexlint check --typed --write-baseline .aexlint-baseline src/billing
```

With paths, `--write-baseline` replaces only the entries of files under them and keeps the rest, so the change shows exactly what was accepted, a branch behind its target cannot drop entries for other files, and two branches conflict only where they touch the same files. Without paths it replaces the whole file. Entries stay until their path is recorded again, so a fixed finding can come back in that file unreported. Upgrading aexlint or changing ignore patterns changes which findings exist: record the whole file again in the same change. A rule's level does not: info findings are recorded and skipped like errors, so the baseline stays valid when a rule moves between error and info, and CI shows only new info findings. An `"off"` rule does not run, so recording again after turning it off drops its entries.

Checking only the changed files is faster but misses findings a change causes in files it does not touch, such as callers of a changed type or files joining an over-limit spread.

### Reporting only new findings against the base revision

Without a committed file, record the findings of the base revision, then check the branch against them:

```sh
aexlint="$PWD/node_modules/.bin/aexlint"
git worktree add ../base "$(git merge-base origin/master HEAD)"
(cd ../base && pnpm install --frozen-lockfile && "$aexlint" check --write-baseline /tmp/aexlint-baseline)
"$aexlint" check --baseline /tmp/aexlint-baseline
```

Use the same version, flags and paths for both runs, from the root of each checkout. This also reports findings fixed on the base, but costs a second install and run per check. A finding is its file, rule and message: it survives moved lines, but comes back when its message changes, when its file is renamed, or when it is caused by a change elsewhere. Identical findings in a file are counted, including those silenced by disable comments. Parse errors are never skipped. When a rule cannot run, such as a typed rule without its backend, `--write-baseline` fails and writes nothing. Baselines apply only to the CLI.

## Plugin setup

Requires Node.js 24+ and Oxlint 1.83.0.

```sh
pnpm add -D oxlint@1.83.0 @aetherall/aexlint
```

`.oxlintrc.json`:

```json
{
  "jsPlugins": ["@aetherall/aexlint"],
  "rules": {
    "aexlint/max-expression-depth": ["warn", { "max": 3 }],
    "aexlint/no-repeated-value-policy": "warn"
  }
}
```

The plugin enables no rules by default. Type-aware rules need the TypeScript setup below; syntax rules need nothing more.

## Rules

### Syntax

| Rule                                                                   | Reports                                                           |
| ---------------------------------------------------------------------- | ----------------------------------------------------------------- |
| [max-expression-depth](rules/max-expression-depth/README.md)           | Nested calls                                                      |
| [max-expression-complexity](rules/max-expression-complexity/README.md) | Work inside one expression                                        |
| [max-decision-depth](rules/max-decision-depth/README.md)               | Nested logical groups and ternaries                               |
| [max-call-assembly](rules/max-call-assembly/README.md)                 | Wide calls drawing on many outside names                          |
| [max-held-context](rules/max-held-context/README.md)                   | Enclosing decisions, loops, and callbacks                         |
| [no-else-if](rules/no-else-if/README.md)                               | `else if` chains                                                  |
| [no-multiline-condition](rules/no-multiline-condition/README.md)       | Conditions spanning multiple lines                                |
| [no-positional-separator](rules/no-positional-separator/README.md)     | Separators placed by a pass's position rather than between pieces |
| [prefer-domain-predicate](rules/prefer-domain-predicate/README.md)     | Unnamed classifications built from several checks                 |

### Type-aware

| Rule                                                                           | Reports                                                                             |
| ------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------- |
| [prefer-truthy-presence-check](rules/prefer-truthy-presence-check/README.md)   | Nullish comparisons equivalent to truthiness checks                                 |
| [max-interpretation-spread](rules/max-interpretation-spread/README.md)         | Literal unions interpreted across too many files                                    |
| [max-projection-spread](rules/max-projection-spread/README.md)                 | Repeated object projections across files                                            |
| [no-forgeable-validated-result](rules/no-forgeable-validated-result/README.md) | Validated results callers can construct without validation                          |
| [no-caller-enforced-invariant](rules/no-caller-enforced-invariant/README.md)   | Caller-side checks that a receiving class does not enforce                          |
| [no-repeated-value-group](rules/no-repeated-value-group/README.md)             | Groups of literal values written out in several places                              |
| [no-repeated-value-policy](rules/no-repeated-value-policy/README.md)           | The same literal test and outcome in several files                                  |
| [no-procedural-value-dispatch](rules/no-procedural-value-dispatch/README.md)   | Branches on literal values that contain their own control flow                      |
| [no-external-variant-behavior](rules/no-external-variant-behavior/README.md)   | Variant representations built outside a known owner                                 |
| [no-repeated-selection](rules/no-repeated-selection/README.md)                 | Handlers repeating a test their sibling selector already made                       |
| [no-repeated-conversion](rules/no-repeated-conversion/README.md)               | Conversions written identically in several places                                   |
| [no-repeated-presence-check](rules/no-repeated-presence-check/README.md)       | Presence checks a called function already makes                                     |
| [no-fact-outside-owner](rules/no-fact-outside-owner/README.md)                 | Facts about a type's values established outside its owner                           |
| [no-embedded-translation](rules/no-embedded-translation/README.md)             | Variant fields read into the surrounding state instead of a projection              |
| [no-split-result](rules/no-split-result/README.md)                             | Outcomes split across optional result fields, or across values a decision sets      |
| [no-overbroad-type-predicate](rules/no-overbroad-type-predicate/README.md)     | Type predicates that reject values their declared target permits                    |
| [no-lookup-fallback](rules/no-lookup-fallback/README.md)                       | Lookups naming most literal values and giving the rest one constant                 |
| [no-widened-union](rules/no-widened-union/README.md)                           | `string` parameters and results compared with literals hiding a union               |
| [no-detached-assertion](rules/no-detached-assertion/README.md)                 | Entry assertions that hold only because of an earlier size or key check             |
| [no-default-outside-owner](rules/no-default-outside-owner/README.md)           | Defaults of optional properties that readers outside the owner repeat or contradict |
| [no-detached-key](rules/no-detached-key/README.md)                             | Map values whose methods are given the key they are stored under                    |
| [no-lost-write](rules/no-lost-write/README.md)                                 | Field and element writes replaced before anything can read them                     |
| [no-deferred-entry](rules/no-deferred-entry/README.md)                         | Entries a local collection only holds back for the one loop over it                 |
| [no-inline-scan](rules/no-inline-scan/README.md)                               | Loops emitting values computed from state carried across passes                     |
| [no-derivation-outside-owner](rules/no-derivation-outside-owner/README.md)     | Values computed from a property the same way by several readers outside its owner   |
| [no-homeless-function](rules/no-homeless-function/README.md)                   | Functions reading or building a project type without living on it, with their home  |
| [no-private-step](rules/no-private-step/README.md)                             | Private methods called once, or only working through one injected collaborator      |

`max-held-context` allows `else if` chains and `no-else-if` reports them; early returns satisfy both.

## Type-aware setup and limits

- Typed rules analyse files that belong to a TypeScript 7-compatible `tsconfig.json` project with dependencies installed. Files outside every project, such as scripts or configuration files no `tsconfig.json` includes, get syntax rules only. Referenced projects may need declaration outputs built first.
- `prefer-truthy-presence-check` requires `strictNullChecks`.
- Run `tsc` too: type errors are not reported, and unresolved types make rules skip checks.
- Use plain `oxlint`, not `--type-aware`. The plugin runs its own bundled backend for Linux, macOS and Windows on x64 and arm64; no Go needed. It starts with every run, which adds about 10 ms when only syntax rules are enabled.
- Some rules read the whole program, including files outside the lint command. Project code is every non-declaration file outside `node_modules`; linked workspace packages count.
- Setup errors fail the run. Editor integration (`oxlint --lsp`) is not supported.

## Development

See the [development guide](https://github.com/Aetherall/aexlint/blob/master/docs/development.md).
